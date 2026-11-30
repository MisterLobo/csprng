<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: ListAvailability 503 — GetSettings missing-row sentinel swallowed by mapStoreError

- **Type:** bugfix
- **Priority:** P2
- **Tags:** provider-journey, availability
- **Status:** in-progress
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** backend-dev (implementer); testing (pending); QA (pending); backend-lead (pending closer)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`

## Goal

`GET /api/v1/provider/availability` (Core `ListAvailability`) stops returning
HTTP 503 `upstream_unavailable` for a provider that has no
`provider_settings` row yet, by making the missing-settings sentinel survive
`BunStore.GetSettings`' error mapping so `ListAvailability`'s existing
"no settings row is not an error" branch actually fires on the production
store, exactly as it already does on the in-memory store.

## Background / context

After TKT-336 (bearer threading) and TKT-334/335 (role fixes),
`GetProviderProfile` works live with a `c.independent` JWT, but the
availability list still 503s. Hop-by-hop trace (live dev stack: web :3000,
gateway :3001, Core gRPC :50051, tenant `ggwp`):

- Web client (`providerApi.listAvailability(bearer)`) and web proxy: correct
  (TKT-336). Live `GET /api/v1/provider/availability` with no bearer →
  `401 invalid_or_expired` (gateway `AuthMiddleware`); web proxy without a
  session cookie → `401` (gateway never called). Outer hops verified live.
- Gateway `ProviderJourneyController.listAvailability`
  (`provider-journey.controller.ts:64`) → `forward('ListAvailability', …)` →
  `ProviderJourneyGrpcBackend.listAvailability` (`backends.ts:351`): backend
  wired, bearer forwarded as metadata. Gateway `mapError` maps Core
  `UNAVAILABLE` → 503 `upstream_unavailable`
  (`provider-journey.service.ts:228-238`).
- Core `Service.ListAvailability` (`providerjourney/service.go:191-229`):
  `authorize()` OK (Subject wired — `ResolveProviderBySubject` resolves on the
  live DB), `Store.LoadSchedule` OK, then the settings branch:
  `GetSettings` error → `errors.Is(err, availability.ErrSettingsNotFound)`
  false → `mapErr(err)` → `codes.Unavailable` ("store unavailable").
- Live-DB probe (in-process `providerjourney.Service` + real `BunStore`
  wired like `server.go:1491-1573`, `c.independent` TenantContext, live
  `DATABASE_URL`): `ResolveProviderBySubject` nil, `LoadSchedule` nil,
  `GetSettings` → `availability: store unavailable: availability: provider settings not found`,
  `ListAvailability` → `code=Unavailable message="store unavailable"`.
  DB is up, schema `tenant_ggwp` exists with all four tables — DB-down /
  tenant-schema-missing / store-nil / deadline are all ruled out.

## Scope

- In scope:
  - `apps/core/internal/availability/bun_store.go`: `mapStoreError` — let the
    `ErrSettingsNotFound` sentinel pass through unchanged, like its sibling
    `ErrProviderNotFound`/`ErrBlockNotFound`/`ErrOverrideNotFound` sentinels.
  - Covering test at the defective seam (availability package).
- Out of scope / non-goals: `ListAvailability` / `GetProviderSettings`
  semantics (unchanged — missing settings row already means "no settings"
  for the list and 404 for the single-read, on the memory store);
  gateway, web, onboarding / tenant-journey (untouched); TKT-125 family
  (untouched).

| Interface | This ticket | Owner |
| --------- | ----------- | ----- |
| `BunStore.GetSettings` / `mapStoreError` error identity | Preserve `ErrSettingsNotFound` | this ticket |
| `ListAvailability` settings branch (`service.go:216-222`) | Does not own (already correct against a sentinel it can match) | providerjourney (unchanged) |
| Gateway error mapping (503 translation) | Does not own (correct) | gateway (unchanged) |
| Onboarding / tenant-journey / TKT-125 | Does not own | untouched |

## Implementation details

- `mapStoreError` (`bun_store.go:608-618`) special-cases six sentinels and
  returns them unchanged; every other error becomes
  `fmt.Errorf("%w: %v", ErrStoreUnavailable, err)`. The `%v` renders the
  inner error's text but does NOT wrap it, so `errors.Is(err,
  ErrSettingsNotFound)` is false by construction. Adding
  `ErrSettingsNotFound` to the pass-through `errors.Is` list restores the
  sentinel identity with no change to the store-unavailable wrapping of any
  genuine failure. The pass-through is the established sibling pattern
  (three NotFound sentinels already pass through there).
- `MemoryStore.GetSettings` (`memory_store.go:517`) already returns the raw
  sentinel, which is why hermetic providerjourney tests never saw this:
  they run on the memory/fake store, never on `BunStore`.
- `GetProviderSettings` (`service.go:232-244`) reads the same sentinel
  through `mapErr` (`service.go:425-427` → `codes.NotFound`); the fix also
  restores its 404-for-missing-row contract on the production store, which
  is the same one-line cause, not a second fix.

## Reproduction

**Steps to reproduce** (in-process against the live dev DB, Core's own
wiring — no JWT minting needed, TenantContext stands in for the validated
claim; live stack 2026-11-10, tenant `ggwp` schema `tenant_ggwp`, first
`providers` row's `user_id` as subject, `roles=[c.independent]`):

1. Build `availability.NewBunStore(bunDB, scopeResolver)` with the
   `server.go:1171` directory resolver and
   `providerjourney.NewService` with `Deps{Store, Blocks, Overrides,
   Settings, Subject}` all = that store (the `server.go:1545` shape).
2. Call `ListAvailability` with `authz.WithTenantContext` carrying
   `{UserID: subject, TenantID: ggwp, Roles: [RoleIndependent]}`.

**Expected:** `200`-equivalent list response (blocks/overrides, no settings).

**Actual:** gRPC `Unavailable` "store unavailable" — the provider has no
`provider_settings` row, `GetSettings` returns the sentinel wrapped inside
`ErrStoreUnavailable`, the `errors.Is(…, ErrSettingsNotFound)` branch at
`service.go:219` does not fire, `mapErr` emits `codes.Unavailable`, and the
gateway translates that to HTTP 503 `upstream_unavailable`.

**Reproduces on:** HEAD `0ccca81a4` + dirty tree (no availability-store
change in the dirty set); live dev stack above. A hermetic equivalent:
`errors.Is(mapStoreError(ErrSettingsNotFound), ErrSettingsNotFound)` is
false at HEAD.

**The fix** — one line in `apps/core/internal/availability/bun_store.go`
(`mapStoreError`, the existing pass-through `errors.Is` chain): add
`errors.Is(err, ErrSettingsNotFound)`. `BunStore.GetSettings` then returns
the raw sentinel for a missing row (as `MemoryStore` does), the
`ListAvailability` branch fires, and the response carries no settings
instead of a 503. No gateway, web, or RPC-semantics change: the cause
(destroyed sentinel identity) is removed, not masked.

## Plan

1. Add `ErrSettingsNotFound` to the `mapStoreError` pass-through.
2. Covering test in `apps/core/internal/availability/bun_store_test.go`
   pinning that the sentinel survives `mapStoreError` (and is not
   reclassified as store-unavailable).
3. Re-run availability + providerjourney suites; `go vet`; doc-integrity.
4. Atomic commit by explicit pathspec with `Refs: TKT-342`, never push.
   (≤5 production lines and no risk-list surface → narrow path: tests +
   static + doc-integrity, no QA-stage code review.)

## Decision log

| Date | Decision | Reasoning |
| ---- | -------- | --------- |
| 2026-11-10 | Fix in `mapStoreError`, not in `GetSettings` or `ListAvailability` | The sentinel is destroyed at exactly one point — the shared error mapper every BunStore read passes through — and `ListAvailability`'s branch is already written against the raw sentinel `MemoryStore` returns. Editing each caller would be three fixes for one defect; editing `GetSettings` alone would leave every future `mapStoreError` caller of settings errors tripping on the same wrap. The pass-through is the mapper's own established pattern for sibling sentinels. |
| 2026-11-10 | New ticket TKT-342 rather than extending TKT-336 | TKT-336 is closed and its scope is the web bearer leg; this is a Core store error-identity defect on a different surface (ListAvailability's settings branch), with its own repro. |

## Acceptance criteria

- [ ] AC1 `grep -n "ErrSettingsNotFound" apps/core/internal/availability/bun_store.go` shows the sentinel inside `mapStoreError`'s pass-through chain
- [ ] AC2 `go test ./internal/availability/ -run 'TestMapStoreError|TestBunStore' -count=1` → exit 0, including a test pinning `errors.Is(mapStoreError(ErrSettingsNotFound), ErrSettingsNotFound)` and the negative (`!errors.Is(…, ErrStoreUnavailable)`)
- [ ] AC3 `go test ./internal/providerjourney/ -count=1` → exit 0 (no regression on the list path)
- [ ] AC4 `go vet ./internal/availability/ ./internal/providerjourney/` → exit 0
- [ ] AC5 `node scripts/gate-doc-integrity.mjs --quiet` → REGRESSION=0
- [ ] AC6 This ticket records the exact repro (in-process probe + hop trace with file:line) and the one-line fix with file:line
- [ ] AC7 No gateway/web/onboarding file in the diff

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | backend-dev | AC1–AC5 executed green (see Verification); fix committed under `Refs: TKT-342` (SHA recorded at close) | in-progress; testing/QA evidence recorded here, team-lead close pending. Narrow path (1 production line, no risk-list surface) — no QA-stage code review required. |

## Verification

- Live outer hops (2026-11-10, gateway :3001 / web :3000): `GET /api/v1/provider/availability` no bearer → `401 invalid_or_expired` (AuthMiddleware); `GET /api/provider-journey/provider/availability` no cookie → `401 invalid_or_expired` (web proxy, gateway never called).
- Live-DB in-process repro (pre-fix): `ListAvailability` → `code=Unavailable message="store unavailable"` with `ResolveProviderBySubject`/`LoadSchedule` nil and `GetSettings` → `availability: store unavailable: availability: provider settings not found`. Post-fix (same probe, fixed tree): `ListAvailability OK blocks=0 overrides=0 settings=false`; `GetSettings` → `availability: provider settings not found` (raw sentinel). DB up, schema `tenant_ggwp` + all four availability tables present, 23 provider rows — DB-down/schema-missing/store-nil/deadline ruled out.
- `go test ./internal/availability/ -run 'TestMapStoreErrorPreservesSettingsNotFound|TestBunStoreFailsClosedWithoutDBOrTenant' -count=1 -v` → both PASS.
- `go test ./internal/availability/ ./internal/providerjourney/ -count=1` → ok both. `mapStoreError` coverage 100.0% (`bun_store.go:608`).
- `go vet ./internal/availability/ ./internal/providerjourney/` → exit 0. `gofmt -l` on both touched Go files → clean.
- `node scripts/gate-doc-integrity.mjs --quiet` → REGRESSION=0. Session stamp-order/future gates → PASS.

## Files touched (TKT-342)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-342-list-availability-settings-sentinel.md` | This ticket | pending |
| `docs/tickets/README.md` | Index row | pending |
| `apps/core/internal/availability/bun_store.go` | `ErrSettingsNotFound` in `mapStoreError` pass-through | pending |
| `apps/core/internal/availability/bun_store_test.go` | `TestMapStoreErrorPreservesSettingsNotFound` | pending |
| `docs/sessions/2026-11-10.md` | Session section appended | pending |
