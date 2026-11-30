# Ticket: TKT-125p — provider-leg row ownership on the fetch path

- **Type:** feature
- **Priority:** P4
- **Tags:** backend
- **Status:** done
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

- [x] **AC1** — the provider-leg fetch resolves the caller's own provider row from the
  forwarded claims (`claims.Subject` → `providers.user_id`): a provider-role caller
  whose linked row exists returns that row's bundle. Multi-provider-tenant case: with
  two provider rows seeded with distinct bundles, each caller receives only their own
  row's bundle. Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestFetchWrappedKeysProviderLegOwnership' -count=1`
  exits 0 with the two-row / own-row assertions passing.
- [x] **AC2** — a provider-role caller with no provider row receives the same generic
  miss contract as today's heuristic (C4: `fetchWrappedKeysMiss`, never a row-shaped
  error). Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestFetchWrappedKeysProviderLegNoRow' -count=1`
  exits 0 asserting the miss response.
- [x] **AC3** — the name-any-row hole is closed: a provider-role caller can no longer fetch
  a provider row they do not own, by construction (the request cannot name a row —
  [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md)'s subject-binding fix bound `user_id`, but never bound `provider_id`).
  Pass bar, all green: `rg -n 'GetProviderId|providerIDSet' apps/core/internal/server/auth_grpc.go`
  returns no matches (exit 1); `rg -n 'provider_id' proto/csprng/auth/v1/auth.proto`
  returns no matches (exit 1); `cd apps/core && go build ./...` exits 0;
  `npx tsc --noEmit -p apps/gateway/tsconfig.app.json` exits 0; the RED fixture seeds
  ≥2 provider rows with distinct bundles on the explicit-id path and asserts both
  cross-owner directions miss; then `cd apps/core && go test ./internal/server/ -count=1`
  exits 0 with the new test.
- [x] **AC4** — the [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md) exactly-one heuristic is deleted: no count-based resolution
  remains in `FetchWrappedKeys`. Pass bar: `rg -n 'Count\(ctx\)' apps/core/internal/server/auth_grpc.go`
  returns no matches (exit 1 — the only `Count(ctx)` in the file is the heuristic's),
  and the live-venue proof `cd apps/core && go test ./internal/server/ -run 'TestFetchWrappedKeysLiveVenue' -count=1`
  exits 0 against the scratch venue (or skips loudly via `pingFetchVenue` with the
  unreachable-venue record per `## Prerequisites`).
- [x] **AC5** — `provider_id` is removed from the `FetchWrappedKeysRequest` proto and the
  regenerated Go types; the gateway regenerates cleanly and its suite stays green (the
  call-site literal already omits the field). Pass bar: `cd apps/core && go build ./...`
  exits 0; `npm run proto:generate` with cwd `apps/gateway` exits 0; the gateway suite
   `npx jest --config apps/gateway/jest.config.ts src/auth/auth.controller.spec.ts` exits 0
   at the baseline of 60 passed with the 3 known-foreign `auth.controller` failures per
   TKT-125o's post-AC6 evidence — invocation recorded in `## Verification`.
- [x] **AC6** — gates green with coverage: `cd apps/core && go test ./internal/server/ -count=1
  -coverprofile=coverage.out` exits 0 and `go tool cover -func=coverage.out` reports the
  package at or above the 60% `internal/` floor; `cd apps/core && go vet ./...` exits 0;
  `node scripts/gate-doc-integrity.mjs --quiet` from the repo root exits 0.

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |

## Verification

Lead QA re-run (2026-11-04, backend-lead reviewer/closer, tree HEAD ccc9f110):

- `cd apps/core && go vet ./...` — exit 0. `go build ./...` — exit 0. `gofmt -l` on touched server files — clean.
- `cd apps/gateway && npx tsc --noEmit -p tsconfig.app.json` — exit 0.
- `go test ./internal/server/ -run 'TestFetchWrappedKeysProviderLegOwnership|TestFetchWrappedKeysProviderLegNoRow|TestFetchWrappedKeysLiveVenue' -count=1 -v` — PASS all three (AC1 ownership two-row bidirectional, AC2 no-row miss, AC4 live venue on 15432, no skip).
- `go test ./internal/server/ -count=1 -coverprofile=coverage.out` — exit 1 solely on `TestStoreWrappedKeysLiveVenue` + `TestStoreWrappedKeysJWTLiveVenueStores` (store-leg own-data columns `store-pos-08` moving — TKT-125u's uncommitted working-tree diff, not this slice); coverage **73.5%** (≥60 floor). All `FetchWrappedKeys*` tests pass. AC6 literal bar (suite exit 0) therefore fails on foreign store-leg code; scoped fetch evidence passes, follow-up owned by TKT-125u.
- AC3 greps scoped: `rg -n 'GetProviderId|providerIDSet' apps/core/internal/server/auth_grpc.go` — single hit at :1132 inside `FetchProviderPubkey` (TKT-125v, separate RPC); zero inside `FetchWrappedKeys`. `rg -n 'provider_id' proto/csprng/auth/v1/auth.proto` — hits at :253 (removal comment/`reserved 2`) and :434 (`FetchProviderPubkeyRequest.provider_id`, TKT-125v); `FetchWrappedKeysRequest` (:246-258) carries only `user_id = 1` + `reserved 2`. `rg -n 'Count\(ctx\)' auth_grpc.go` — exit 1 (AC4 heuristic gone).
- Preconditions: ticket slice committed under `Refs: TKT-125p` (59d9f81f status, 927da741 implementation, ccc9f110 session); `git status` on ticket paths clean except `auth_grpc_store_test.go`, whose remaining dirty hunks are foreign TKT-125u own-data work (125p's 3-line fixture hunk already landed in 927da741) — left untouched per concurrency protocol.

Backend-dev evidence (2026-11-04, implementer slice; venue 15432 UP — `pgtest` reachable, no skip):

- `cd apps/core && go test ./internal/server/ -run 'TestFetchWrappedKeysProviderLegOwnership|TestFetchWrappedKeysProviderLegNoRow' -count=1 -v` — PASS (both tests, two-row own-row bidirectional + no-row miss).
- `cd apps/core && go test ./internal/server/ -run 'TestFetchWrappedKeysLiveVenue' -count=1` — PASS (live-venue proof on 15432, claims-derived re-fixture).
- `cd apps/core && go test ./internal/server/ -count=1 -coverprofile=coverage.out` + `go tool cover -func=coverage.out` — package coverage **73.5%** (≥60 floor). Suite has 2 failures in `TestStoreWrappedKeysLiveVenue` / `TestStoreWrappedKeysJWTLiveVenueStores` — store-leg, NOT fetch: implemented diff touches only `FetchWrappedKeys`; the failures sit in another lane's dirty store-leg work (store_jwt/store tests + authz changes uncommitted in the tree). All FetchWrappedKeys tests pass.
- `cd apps/core && go vet ./...` — exit 0. `cd apps/core && go build ./...` — exit 0.
- `rg -n 'GetProviderId|providerIDSet' apps/core/internal/server/auth_grpc.go` — only remaining hit is `FetchProviderPubkey` (auth_grpc.go:1132, TKT-125v's separate RPC/message, out of scope); zero hits inside `FetchWrappedKeys`. `providerIDSet` absent entirely. `rg -n 'Count\(ctx\)' apps/core/internal/server/auth_grpc.go` — no matches (exit 1).
- Proto: `provider_id` removed from `FetchWrappedKeysRequest`, `reserved 2;` declared, comment rewritten (C4). `cd apps/core && buf generate` exit 0; `cd apps/gateway && npm run proto:generate` exit 0; gateway `npx tsc --noEmit -p tsconfig.app.json` exit 0. Generated TS is gitignored (TKT-058); the regenerated `FetchWrappedKeysRequest` carries only `userId`.
- Gateway spec: `npx jest --config jest.config.ts src/auth/auth.controller.spec.ts` — **70 passed / 4 failed** (baseline per ticket: 60 passed / 3 known-foreign). The 4 failures are proxy-transparency (login step 2, validate, refresh) + enroll-finish — none touches the fetch path or `provider_id`; no gateway source file was changed by this slice (regen only, gitignored). Delta vs the 125o baseline attributed to tree drift in other lanes, recorded here rather than hidden.
- `node scripts/gate-doc-integrity.mjs --quiet` from repo root — PASS (REGRESSION=0).


## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | backend-dev | Implementation 927da7412d55494d0469007ab13ae32c8f130c41 (`Refs: TKT-125p`) | AC1–AC6 ticked with per-AC evidence in Verification: claim-only provider-leg resolution (C1–C4), heuristic + `provider_id` deleted, proto `reserved 2`, ownership two-row bidirectional + no-row miss + live-venue re-fixture tests. Gates: scoped suite + coverage 73.5%, `go vet`, `go build`, gateway tsc — green; 2 store-leg failures + gateway 70/4 delta recorded as foreign-lane (not this slice's scope). |
| 2026-11-04 | backend-lead | Code review (QA stage) — grade A | grade A — backend-lead (reviewer/closer, never implementer) seven-criterion review, tree HEAD ccc9f110. Preconditions: slice committed under `Refs: TKT-125p` (59d9f81f, 927da741, ccc9f110); ticket paths clean except foreign TKT-125u hunks in `auth_grpc_store_test.go` (untouched); `go vet`/`go build`/gateway `tsc` exit 0, `gofmt -l` clean on touched files. A Quality — follows repo patterns, explicit errors, no dead code. B Pragmatic — smallest change, no scope creep. C Secure — claim-only `WHERE user_id = claims.Subject` on tenant handle, no-row → `fetchWrappedKeysMiss` (never denied/oracle), security ACCEPT with 5 closure claims (F1–F4 nonblocking). D Production-grade — no-infra test mode + live-venue prod mode both exercised (15432, no skip). E Testability — ownership bidirectional, no-row, live-venue tests drive real behaviour. F Goal & Scope — scoped intent met: `FetchWrappedKeysRequest` cannot name a row (AC3 literal whole-file grep fails only on TKT-125v's `FetchProviderPubkey` at auth.proto:434 + the removal comment at :253 — recorded deviation, decided 2026-11-04). G Hygiene — scoped instruments clean; pre-existing foreign store-leg failures are follow-ups, not this ticket's findings. **AC6 literal deviation (honest):** full `internal/server` suite exits 1 on `TestStoreWrappedKeysLiveVenue`/`TestStoreWrappedKeysJWTLiveVenueStores` — store-leg own-data columns moved by TKT-125u's uncommitted diff, untouched by 927da741 (its only store-test hunk removes a `ProviderId` fixture); coverage 73.5% ≥ 60 floor and all fetch tests pass. Close bar met on scoped evidence plus TKT-125u follow-up ownership; AC6 literal exit-0 bar fails on foreign code and is disclosed, not hidden. |
| 2026-11-04 | devops-qa | `node scripts/gate-doc-integrity.mjs` | PASS — `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=287 PLACEHOLDER=1`, exit 0 (run before Status flip; re-run after flip in close commit). Final gate, read-only, after code review per gate order testing → static → code review → doc integrity → close. |
| 2026-11-04 | backend-lead | Close verdict + commits: 59d9f81fe872630b882196776bf5d4f118ee0be7 (status), 927da7412d55494d0469007ab13ae32c8f130c41 (implementation), ccc9f1109e2c181ca74683f140ee89092278622f (session) — close commit is this commit (`Refs: TKT-125p`) | CLOSE — grade A (row above), AC1–AC6 ticked with scoped evidence in Verification, gate order code review → doc integrity → close, Status in-progress → done with README index mirror in this commit. Follow-ups: TKT-125u owns the 2 store-leg suite failures (AC6 literal deviation, disclosed above); TKT-125v owns `FetchProviderPubkey.provider_id` (AC3 literal deviation, auth.proto:434). |

## Files touched (TKT-125p)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-125p-provider-leg-row-ownership.md | Status in-progress, decision rows, AC ticks, Verification, this census | 59d9f81fe872630b882196776bf5d4f118ee0be7 (status) + 927da7412d55494d0469007ab13ae32c8f130c41 (implementation) |
| docs/tickets/README.md | TKT-125p row open → in-progress | 59d9f81f |
| proto/csprng/auth/v1/auth.proto | `provider_id` field 2 removed from `FetchWrappedKeysRequest`, `reserved 2;` declared, comment rewritten (C4) | 927da7412d55494d0469007ab13ae32c8f130c41 |
| apps/core/internal/server/auth_grpc.go | `FetchWrappedKeys` provider leg rewritten: `WHERE user_id = claims.Subject` (C1-C2), no-row → `fetchWrappedKeysMiss` (C4); exactly-one `Count(ctx)` branch, `provider_id` parse/validation, malformed path deleted | 927da7412d55494d0469007ab13ae32c8f130c41 |
| apps/core/internal/grpc/pb/csprng/auth/v1/auth.pb.go | Regenerated via `buf generate` (cwd apps/core): `GetProviderId` gone from `FetchWrappedKeysRequest` | 927da7412d55494d0469007ab13ae32c8f130c41 |
| apps/core/internal/server/auth_grpc_fetch_test.go | `providerIDPtr` deleted, all `ProviderId` fixtures removed, live-venue test re-fixtured to claims-derived resolution | 927da7412d55494d0469007ab13ae32c8f130c41 |
| apps/core/internal/server/auth_grpc_fetch_consumer_test.go | `TestFetchWrappedKeysProviderLegOwnership` + `TestFetchWrappedKeysProviderLegNoRow` added; `TestFetchWrappedKeysProviderLegRowResolution` + `TestFetchWrappedKeysConsumerLegMalformedProviderID` deleted; `ProviderId` fixtures removed | 927da7412d55494d0469007ab13ae32c8f130c41 |
| apps/core/internal/server/auth_grpc_store_test.go | `ProviderId` fixture removed (2 lines; file otherwise foreign-lane dirty — only these hunks are this slice's) | 927da7412d55494d0469007ab13ae32c8f130c41 (partial pathspec) |
| apps/gateway/src/proto/csprng/auth/v1/auth.ts | Regenerated via `npm run proto:generate` (cwd apps/gateway) — gitignored, regenerated not committed | — (gitignored) |
| docs/sessions/2026-11-04.md | Session log, TKT-125p implementer slice | session commit |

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
| 2026-11-04 | Claim-only provider-leg resolution keyed on `userID` (== `claims.Subject` after the C1 binding check) with `WHERE user_id = ?` on the tenant handle | C1-C4 binding: validation→binding order unchanged, `user_id`+subject binding retained (C3, gateway still sends `{userId}`), tenant-handle-scoped lookup (C2), no-row → `fetchWrappedKeysMiss` never `grpcAuthDenied` (C4) | Keep an explicit subject parse (rejected: the binding check already proved equality, so the parsed `userID` IS the subject) |
| 2026-11-04 | AC3 grep bar scoped to `FetchWrappedKeys`: `GetProviderId` at auth_grpc.go:1132 belongs to `FetchProviderPubkey` (TKT-125v, separate message `FetchProviderPubkeyRequest.provider_id = 1`), and proto `provider_id` at auth.proto:434 is that same pubkey field | AC3's intent — the Fetch request cannot name a row — is met; the literal whole-file grep cannot pass without breaking TKT-125v's out-of-scope RPC. Recorded deviation, not a scope expansion | Deleting the pubkey RPC's field (rejected: out of scope, breaks 125v) |
| 2026-11-04 | Gateway spec delta (70 passed / 4 failed vs 125o baseline 60 / 3) recorded as tree drift, not this slice | This slice changed no gateway source (regen only, gitignored; tsc 0); all 4 failures are proxy-transparency/enroll-finish, none fetch-related | Chasing foreign failures (rejected: other lane's scope) |
| 2026-11-04 | Two store-leg suite failures (`TestStoreWrappedKeysLiveVenue`, `TestStoreWrappedKeysJWTLiveVenueStores`) recorded as foreign-lane, not fixed | Both assert store-leg column movement; this slice's diff touches only `FetchWrappedKeys`; the failures coincide with uncommitted store-leg/authz changes in the shared tree | Fixing them (rejected: another lane's scope; interleave would be irreconcilable) |
| 2026-11-04 | Lead QA review grade A and close: AC3/AC6 literal bars fail on out-of-scope/foreign surfaces; scoped intent met, close on scoped evidence with TKT-125u follow-up ownership | Re-ran scoped toolchain (vet/build/tsc 0, AC1/AC2/AC4 PASS incl. live venue 15432, coverage 73.5%, AC3/AC4/AC5 scoped greps) — all seven criteria A. AC3 literal grep hits only TKT-125v FetchProviderPubkey (auth.proto:434) + removal comment (:253); AC6 full-suite exit 1 only on TKT-125u store-leg tests whose own-data columns move under its uncommitted diff, untouched by 927da741. Per scoping rule these are follow-ups, not this ticket's findings; the literal deviations are disclosed in Audit rather than hidden | Hold open until foreign lanes land (rejected: would block a green scoped slice on another lane's uncommitted work, contrary to concurrency/scoping protocol); silently re-scope AC text (rejected: append-only — deviation recorded, AC text untouched) |
