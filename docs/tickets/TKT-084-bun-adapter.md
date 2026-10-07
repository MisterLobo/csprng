# Feature: Bun adapter for journey stores (durable replacement for memstore)

- **Type:** feature
- **Tags:** backend, database, durability
- **Status:** in-progress
- **Responsible agent:** supervisor (delegated to backend-dev; direct skeleton here)
- **Created:** 2026-09-14
- **Linked sessions:** `docs/sessions/2026-09-14.md` (executor wiring + adapter start)
- **Linked tickets:** TKT-081 (executor wired; adapter is Slice C — durable store replacement), TKT-026 (Bun migration runner)

## Goal

Replace `NewMemTenantStore()`, `NewMemInvitationStore()`, `NewMemIdempotencyStore()` with Bun-backed adapters (`NewBunTenantStore()`, etc.) backed by `public.tenants` / `public.invitations` / `public.idempotency_records` (new `000007` migration). Keeps `Service` interface unchanged — adapter injects at `newJourneyService`.

## Background / context

TKT-081 wired the in-process executor (`aa747ef`) but kept `NewMemTenantStore()` — the session notes explicitly record: _"Restart loses in-flight wizard rows — acceptable until the Temporal + Bun landing."_ The user (step 3 wizard, empty `tenants` table) hit this live: `PatchTenant` returns `NOT_FOUND` after core restart because the wizard row never hit Bun.

The adapter must:

1. Create `000007_idempotency_records.up/down.sql` (table for `IdempotencyStore`)
2. Implement `TenantStore`, `InvitationStore`, `IdempotencyStore` via Bun (`*bun.DB` query builder, `models.Tenant` / `models.Invitation` structs)
3. Wire adapter in `newJourneyService(cfg)` (one-line injection, same pattern as executor)
4. Keep hermetic tests (no external DB for tests — adapter constructed with in-memory Bun or test DB, same as `journey.NewMemTenantStore()` for unit tests)

## Scope

- In scope: `000007` migration (`up` + `down`); Bun adapter file (`internal/journey/store_bun.go` or `bun_store.go`); adapter tests; `newJourneyService` wiring; session entry
- Out of scope: changing `models/` structs (frozen); changing `service.go` interfaces; changing gateway/web; Temporal SDK swap; `ReapAbandoned` cron (separate)

## Decision log

| Date | Decision | Reasoning | Alternatives rejected |
| --- | --- | --- | --- |
| 2026-09-14 | Direct skeleton (ticket + session + migration skeleton) then delegate full adapter build | User instructed directly; adapter is large (3 interfaces + model mapping + tests) — skeleton records scope, full build delegated | Skip ticket (rejected: rules require ticket for feature/patch); implement fully here (rejected: adapter is multi-file, should be delegated to backend-dev) |

## Acceptance criteria

- [ ] `000007_idempotency_records` migration (`up` + `down`) committed
- [ ] `TenantStore` + `InvitationStore` + `IdempotencyStore` adapter skeleton (interfaces satisfied, compile clean)
- [ ] `newJourneyService` injects adapter when `cfg` indicates Bun mode (or unconditionally if adapter replaces memstore)
- [ ] Session entry records delegation and skeleton evidence
- [ ] Not pushed (local only until adapter gates pass)

## Verification

- Migration file present and valid SQL (`bun_migrations` table entry pattern matching 000001–000006)
- Adapter skeleton compiles (`go build ./...` clean); interface satisfaction verified
- `newJourneyService` injects adapter; existing tests still pass (memstore path preserved for tests until adapter is fully verified)

## Decision log (recorded in session 2026-09-14)

- 00:49 — User instructed "Bun adapter" (direct instruction, no PM delegation possible; PM owns ticket index but task spans backend domain). Skeleton created here: ticket `TKT-084`, session entry, migration skeleton; full adapter build delegated.
- Adapter must match frozen `Tenant` / `Invitation` models (`models/`); use `DefaultProvisioner` + `NewInProcessExecutor` unchanged; `newJourneyService(cfg)` injects adapter instead of `NewMemTenantStore()`.
