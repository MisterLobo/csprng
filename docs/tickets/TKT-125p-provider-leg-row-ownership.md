# Ticket: TKT-125p — provider-leg row ownership on the fetch path

- **Type:** feature
- **Priority:** P4
- **Tags:** backend
- **Status:** in-progress
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementation) (pending); backend-qa (verification) (pending); backend-lead (close)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md)
- **Refs:** [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md) (the exactly-one heuristic this replaces), [TKT-208b](TKT-208b-party-row-linkage-schema.md) (the gate — `providers.user_id` linkage), [ADR-026](../adr/ADR-026-recording-key-hierarchy.md) (party-row doctrine)

## Goal

A provider-role caller's wrapped-key fetch resolves **that caller's own provider row**
from the forwarded claims — never a row named in the request, never a row guessed by a
tenant-wide count. Concretely: once [TKT-208b](TKT-208b-party-row-linkage-schema.md) lands `providers.user_id`, the provider-leg
handler resolves the row by `claims.Subject` → `providers.user_id`, the [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md)
exactly-one heuristic is deleted, and `provider_id` disappears from the
`FetchWrappedKeysRequest` proto. The name-any-row hole closes: today any provider-role
caller can name any provider row id in the tenant and receive its wrapped private key.

## Scope

- In scope:
  - Fetch-path ownership resolution: the provider leg of `FetchWrappedKeys` resolves
    the caller's own provider row by `claims.Subject` → `providers.user_id`.
  - Heuristic deletion: the exactly-one count branch, the `provider_id` parse and
    validation, and the malformed-id `INVALID_ARGUMENT` path are deleted.
  - Proto removal: `provider_id` is removed from `FetchWrappedKeysRequest`
    (`proto/csprng/auth/v1/auth.proto`, field 2) with both sides regenerated and the
    stale comment block rewritten (see Security conditions C4).
- Out of scope / non-goals:
  - Landing `providers.user_id` itself — [TKT-208b](TKT-208b-party-row-linkage-schema.md) (plus its shared atomic commit with
    [TKT-208c](TKT-208c-party-row-enrollment-writer.md)). This ticket is **gated on that landing** and does not duplicate one byte of it.
  - The consumer leg — [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md) already serves it via a guard-skip; consumers never read a
    provider row.
  - Party-row PII columns and their writers — [TKT-208b](TKT-208b-party-row-linkage-schema.md)/[TKT-208c](TKT-208c-party-row-enrollment-writer.md).

## Background

[TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md) (closed) ruled the provider-leg row resolution as: explicit `provider_id` resolves
that row exactly; absent id resolves only when the tenant holds exactly one provider row,
else the generic miss. That heuristic exists because no users→providers linkage exists —
[ADR-026](../adr/ADR-026-recording-key-hierarchy.md):309-310 records the absence as fact. Two dated rulings in [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md)'s decision log
frame this ticket:

- The ruling-ownership supersession (2026-10-11): a person holds **at most one** provider
  row per tenant — [TKT-208a](TKT-208a-pii-row-linkage-ruling.md):78/[TKT-208b](TKT-208b-party-row-linkage-schema.md):24's `providers.user_id UUID NULL UNIQUE` shape,
  corroborated by [ADR-026](../adr/ADR-026-recording-key-hierarchy.md)'s singular framing. The heuristic's justification was
  re-grounded from multiplicity to **ownership**: the reason a first-row pick is wrong is
  that any row named or counted may belong to a different caller.
- Ruling 1 (2026-10-11, [TKT-208](TKT-208-consumer-provider-pii-rows.md) umbrella): [TKT-208b](TKT-208b-party-row-linkage-schema.md) owns the PII columns and its migration
  lands in one shared atomic commit with [TKT-208c](TKT-208c-party-row-enrollment-writer.md) — the linkage is part of that same delta.

So when [TKT-208b](TKT-208b-party-row-linkage-schema.md) lands, `claims.Subject` → `providers.user_id` uniquely determines the
caller's row, and the heuristic becomes unnecessary: the exactly-one count, the
`provider_id` request field, and the name-any-row read all go away together.

## Prerequisites

Live-venue proof ([AC4](#acceptance-criteria)) runs against the dedicated scratch venue:

- **WHAT:** Postgres `csprngtest` on `localhost:15432` (role `csprngtest_app`), Tilt
  resource `pgtest`. Port 15432, never 5432 (the durable cluster never evaluates RLS
  for a superuser/`BYPASSRLS` role).
- **HOW:** `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`;
  probe the port first — a closed port means the `pgtest` pod is not scheduled, not
  that the venue does not exist. `TestFetchWrappedKeysLiveVenue` skips loudly via
  `pingFetchVenue` when unreachable.
- **WHO:** the implementing lane asserts the venue before use; provisioning (if the
  pod is down) is the venue lane's, not this ticket's — implementation slices never
  provision inline.
- **STOP LINE:** if the venue is unreachable, record the missing path and stop; never
  improvise a role, database, or port, and never fall back to the shared 5432 venue.

## Security conditions

Recorded from the promotion review's security lane. None changes the design — they pin
what the implementation must preserve:

- **C1 — validation→binding order, subject-keyed resolution only.** Preserve
  `apps/core/internal/server/auth_grpc.go:398-461`: bearer extraction, denial-list,
  claims validation, issuer/tenant checks, tenant resolution, then the
  `user_id`→`claims.Subject` binding — in that order. The new ownership resolution is
  keyed on `claims.Subject` only; no request-carried field selects a row.
- **C2 — tenant-handle-scoped lookup.** The row lookup runs on the tenant handle with
  `WHERE user_id = subject` (the caller from C1), never a cross-tenant or
  tenant-wide select.
- **C3 — retain `user_id` + subject binding.** The `user_id` field and its
  `claims.Subject` binding stay (the gateway fetch leg depends on them — it sends
  `{ userId }` from the token `sub`); only the `provider_id` selector goes away.
- **C4 — explicit no-row → miss mapping + proto comment rewrite.** A caller with no
  provider row maps to `fetchWrappedKeysMiss` (never `grpcAuthDenied`, else the
  denial-vs-miss split becomes a role oracle). On removal, rewrite the now-false
  comment block at `proto/csprng/auth/v1/auth.proto:227-243` and regenerate both
  sides (Go via `buf generate` with cwd `apps/core`; gateway TS via
  `npm run proto:generate` with cwd `apps/gateway`).

## Plan

1. **Gate:** do not start before [TKT-208b](TKT-208b-party-row-linkage-schema.md)'s migration lands (the shared [TKT-208b](TKT-208b-party-row-linkage-schema.md)+[TKT-208c](TKT-208c-party-row-enrollment-writer.md) commit).
2. **Rewrite the provider-leg resolution** in `apps/core/internal/server/auth_grpc.go`
   (`FetchWrappedKeys`): resolve the provider row by looking up the caller's `claims.Subject`
   against `providers.user_id` (C1–C2); a caller with no provider row gets the same generic miss
   contract the heuristic returns today (C4 — no row-shaped error leakage).
3. **Delete the heuristic**: the exactly-one count branch, the `provider_id` parse and
   validation, and the malformed-id INVALID_ARGUMENT path. Fixture churn is expected:
   `providerIDPtr` call sites in both fetch test files (`auth_grpc_fetch_test.go`,
   `auth_grpc_fetch_consumer_test.go`) go away; `TestFetchWrappedKeysConsumerLegMalformedProviderID`
   is deleted or rewritten (its shape is unrepresentable without the field);
   `TestFetchWrappedKeysLiveVenue` is re-fixtured to claims-derived resolution.
4. **Remove `provider_id` from the proto** (`proto/csprng/auth/v1/auth.proto`, field 2)
    and declare `reserved 2;` so the number cannot be
   recycled; rewrite the comment block per C4 and regenerate both sides — Go via
   `buf generate` with cwd `apps/core`, gateway TS via `npm run proto:generate` with
   cwd `apps/gateway`. The gateway TS side is regenerated but gitignored ([TKT-058](TKT-058-shared-proto-contracts.md));
   the gateway's call-site literal already carries no `provider_id` key ([TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md)'s
   reopen proved the optionality is wire-level), so no gateway behavior changes.
5. **RED/GREEN the hole closure**: a test where a provider-role caller names a *different*
   provider row id fails before the fix and is structurally impossible after; the new
   ownership test seeds a two-provider tenant with distinct bundles and asserts each
   caller receives only their own row, in both directions.
6. **Hand off**: the fetch path's party resolution is then fully claims-derived (party
   from `roles[]`, row from `sub`), matching the handler's own tenant rule ("the request
   carries no tenancy").
7. **QA gate (owners: backend-qa with backend-dev evidence):** run the ticket's scoped
   suite with coverage (`cd apps/core && go test ./internal/server/ -count=1
   -coverprofile=coverage.out && go tool cover -func=coverage.out`) and static analysis
   (`cd apps/core && go vet ./...`); run `node scripts/gate-doc-integrity.mjs --quiet`
   from the repo root; record all three results in `## Audit`. The `./internal/server/`
   scope is the ticket's scoped suite (the fetch handler and its fixtures live there);
   the coverage form above is the bar.
8. **Lead close-out (owner: backend-lead):** verify 100% ACs ticked, all commits landed,
   QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit`
   and flip `Status` in the same commit.

## Acceptance criteria

- [ ] **AC1** — the provider-leg fetch resolves the caller's own provider row from the
  forwarded claims (`claims.Subject` → `providers.user_id`): a provider-role caller
  whose linked row exists returns that row's bundle. Multi-provider-tenant case: with
  two provider rows seeded with distinct bundles, each caller receives only their own
  row's bundle. Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestFetchWrappedKeysProviderLegOwnership' -count=1`
  exits 0 with the two-row / own-row assertions passing.
- [ ] **AC2** — a provider-role caller with no provider row receives the same generic
  miss contract as today's heuristic (C4: `fetchWrappedKeysMiss`, never a row-shaped
  error). Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestFetchWrappedKeysProviderLegNoRow' -count=1`
  exits 0 asserting the miss response.
- [ ] **AC3** — the name-any-row hole is closed: a provider-role caller can no longer fetch
  a provider row they do not own, by construction (the request cannot name a row —
  [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md)'s subject-binding fix bound `user_id`, but never bound `provider_id`).
  Pass bar, all green: `rg -n 'GetProviderId|providerIDSet' apps/core/internal/server/auth_grpc.go`
  returns no matches (exit 1); `rg -n 'provider_id' proto/csprng/auth/v1/auth.proto`
  returns no matches (exit 1); `cd apps/core && go build ./...` exits 0;
  `npx tsc --noEmit -p apps/gateway/tsconfig.app.json` exits 0; the RED fixture seeds
  ≥2 provider rows with distinct bundles on the explicit-id path and asserts both
  cross-owner directions miss; then `cd apps/core && go test ./internal/server/ -count=1`
  exits 0 with the new test.
- [ ] **AC4** — the [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md) exactly-one heuristic is deleted: no count-based resolution
  remains in `FetchWrappedKeys`. Pass bar: `rg -n 'Count\(ctx\)' apps/core/internal/server/auth_grpc.go`
  returns no matches (exit 1 — the only `Count(ctx)` in the file is the heuristic's),
  and the live-venue proof `cd apps/core && go test ./internal/server/ -run 'TestFetchWrappedKeysLiveVenue' -count=1`
  exits 0 against the scratch venue (or skips loudly via `pingFetchVenue` with the
  unreachable-venue record per `## Prerequisites`).
- [ ] **AC5** — `provider_id` is removed from the `FetchWrappedKeysRequest` proto and the
  regenerated Go types; the gateway regenerates cleanly and its suite stays green (the
  call-site literal already omits the field). Pass bar: `cd apps/core && go build ./...`
  exits 0; `npm run proto:generate` with cwd `apps/gateway` exits 0; the gateway suite
   `npx jest --config apps/gateway/jest.config.ts src/auth/auth.controller.spec.ts` exits 0
   at the baseline of 60 passed with the 3 known-foreign `auth.controller` failures per
   TKT-125o's post-AC6 evidence — invocation recorded in `## Verification`.
- [ ] **AC6** — gates green with coverage: `cd apps/core && go test ./internal/server/ -count=1
  -coverprofile=coverage.out` exits 0 and `go tool cover -func=coverage.out` reports the
  package at or above the 60% `internal/` floor; `cd apps/core && go vet ./...` exits 0;
  `node scripts/gate-doc-integrity.mjs --quiet` from the repo root exits 0.

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |

## Verification

<Commands run and their outcomes — filled by the implementing lanes.>

## Audit

| # | Role | Date | Finding | Disposition |
| - | ---- | ---- | ------- | ----------- |

## Risks / open questions

- **[TKT-208b](TKT-208b-party-row-linkage-schema.md) timing.** START is gated on the shared [TKT-208b](TKT-208b-party-row-linkage-schema.md)+[TKT-208c](TKT-208c-party-row-enrollment-writer.md) commit landing
  `providers.user_id`; if that landing slips, this ticket waits — the gate is a START-gate,
  not a promotion block, and no implementation line runs before it.
- **Proto-removal blast radius.** Field 2 is `reserved` on removal, but the gateway TS side
  is gitignored ([TKT-058](TKT-058-shared-proto-contracts.md)) and nothing depends on the
  proto-generate target — a fresh clone does not compile until `npm run proto:generate`
  runs. Both regens are pinned in Plan step 4; any caller still sending `provider_id`
  fails closed on the wire (unknown field), never silently.
- **Venue-unreachable stop line.** If the 15432 scratch venue is down, [AC4](#acceptance-criteria)'s
  live-venue bar cannot execute: record the missing path and stop per `## Prerequisites`;
  never substitute the durable 5432 cluster.
- **Named residual owned by [TKT-208b](TKT-208b-party-row-linkage-schema.md)/[TKT-208c](TKT-208c-party-row-enrollment-writer.md).**
  [TKT-208c](TKT-208c-party-row-enrollment-writer.md) writer integrity and any `NULL`-`user_id` backfill for
  pre-linkage provider rows stay with [TKT-208b](TKT-208b-party-row-linkage-schema.md)/[TKT-208c](TKT-208c-party-row-enrollment-writer.md) — this ticket consumes the linkage, never
  repairs it.

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | TICKET CUT by the Supervisor on the user's direction, after the 208 family review recorded the 125p handoff in TKT-208b (commit 11a2d529) and the ruling chain fully specified the ownership resolution | The TKT-125o decision log's ruling-ownership supersession (2026-10-11) established that after TKT-208b lands, the caller's provider row is uniquely determined by `claims.Subject` → `providers.user_id` (at most one row per person per tenant, TKT-208a:78/208b:24's UNIQUE shape), so `provider_id` and the exactly-one heuristic both become unnecessary — this ticket owns that replacement. The name-any-row hole is live today: TKT-125o's subject-binding fix bound `user_id` to `claims.Subject` but never bound `provider_id`, so any provider-role caller naming any provider row id receives its wrapped private key. Cut rather than parked because the handoff is now recorded in three places (125o's log, 125q's Out-of-scope, 208b's Plan step 6) and the family review's recommended next actions named the cut explicitly | Park it in the decision rows only (rejected: it died unparked once — proposed in 125o's close row, referenced by 125q, gated by 208b, and cut only after the 208 family review surfaced it as an unrecorded dependency; a follow-up with a live security hole and three recorded dependents does not survive as prose). Fold it into 125o's reopen (rejected: 125o is closed and its scope is the claims-derived party determination; the ownership resolution is a distinct change gated on a schema that does not exist yet). Cut it before 208b lands with an unstartable Plan (rejected: the Plan's gate is explicit and the ACs are written against the post-linkage shape; the ticket is reviewable now and implementable the day 208b commits). |
| 2026-10-11 | P4 HELD for this ticket despite the live name-any-row hole | A wrong-tenant-local-caller read returns a wrapped-but-encrypted blob, not plaintext: no live decryption and no data-at-risk exposure in the P0/P1 sense, so the fix is hardening sequenced behind the [TKT-208b](TKT-208b-party-row-linkage-schema.md) gate rather than an incident-grade escalation | Re-level to P0/P1 now (rejected: priority orders selection and never overrides the recorded [TKT-208b](TKT-208b-party-row-linkage-schema.md) START-gate; escalating the number would not unblock a single line of implementation) |
| 2026-10-11 | PROMOTED draft to open on the Supervisor review-until-passed loop — PM re-review PROMOTE (all 9 HOLD findings cleared), security ACCEPT (C1-C4 recorded, AC2/AC3 pins in place), backend advisories folded plus 2 residuals fixed (reserved 2 only per AC3-grep satisfiability; AC5 single auth.controller.spec 60/3 baseline); START remains held on the TKT-208b plus 208c shared landing per Plan step 1 | Every numbered finding across all three lanes is closed with evidence: the PM lane 9 HOLD findings are cleared, the security lane C1-C4 conditions are recorded with AC2/AC3 pins in place, and the backend lane advisories are folded with both residuals fixed and Supervisor-verified by direct read; the ticket is now review-complete and START-gated only, so open describes it and draft does not | Stay draft (rejected: every numbered finding across three lanes is closed with evidence; draft no longer describes the ticket) |
| 2026-11-04 | STARTED implementation: status open to in-progress; TKT-208b gate satisfied (migration 000040, commit 7b407402, parity d19ffcfd) | Gate verified before any implementation line per Plan step 1; START authorization recorded 2026-11-04 | Stay open without implementation (rejected: user authorized START and gate is satisfied) |
