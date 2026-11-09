<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331r — Provider-join wizard schedule-template step (provider_schedules weekly config)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend, availability
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`
- **Parent:** [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md)

## Goal

The provider-join wizard gains a schedule-template step that creates and edits `tenant.provider_schedules` rows — weekly Mon–Sun slot config as JSONB, `valid_from`/`valid_until` window, and the `is_default` flag — persisting through the existing `ProviderSchedule` Bun model (`apps/core/internal/models/tenant.go:329`) and the tenant-provisioned table, so a joining provider leaves the wizard with a named, windowed, optionally-default weekly template instead of the wizard's current availability surface, which covers only blocks/overrides.

## Background / context

- The model exists and is tenant-provisioned: `ProviderSchedule` (`apps/core/internal/models/tenant.go:329-347`) — `id`, `provider_id`, `name`, `description`, `is_default`, `weekly_schedule` (JSONB, `[{"day":0,"slots":[{"start":"09:00","end":"17:00"}]}, ...]`, 7 slots Mon–Sun), `valid_from` (default `now()`), `valid_until` (nullzero), timestamps. It is registered in `TenantModels()` (`tenant.go:381`), carried by the `tenant_template` migration (`000021`), and held to referential discipline by the entity-ID convergence preflight: `providers.default_schedule_id` must reference a schedule of the same provider (`apps/core/internal/models/entity_id_convergence.go:49,193-211`).
- The wizard already has an `AvailabilityStage` (`apps/web/src/app/provider/join/provider-join-wizard.tsx:20`) rendering blocks/overrides list + create/update/delete (`apps/web/src/app/provider/join/page.wizard.spec.tsx:381,624` — "no weekly blocks yet"). Verified by execution at cut: no web/gateway/Core path writes `provider_schedules` today — `grep -rn "ProviderSchedule\|provider_schedules" apps/web/src apps/gateway` → zero hits; the only non-test Go readers are the model, the FK preflight, and migration/template tests. The template is stored config with no write path: that is this ticket's gap.
- Discovery semantics today do not read the template: `availability.Store.LoadSchedule` (`apps/core/internal/availability/ports.go:166`, implementation `bun_store.go:241`) assembles the schedule from blocks/overrides rows only; its consumers are the slot engine (`apps/core/internal/schedule/engine.go:110`), the booking slot checker (`apps/core/internal/server/booking_slot_checker.go:81`), and the provider-journey list leg (`apps/core/internal/providerjourney/service.go:200`). This ticket consumes those semantics as the validity frame (windows, day/slot shape, default-flag discipline); it does not change them (booking slot logic is out of scope below).
- Parent context: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md) (ADR-040 intake family, `open`, P3) owns the wizard journey; [TKT-331n](TKT-331n-step6-profile-availability-obligation.md) (`draft`, P3) decides whether a schedule is a pre-booking obligation — this ticket builds the write surface that obligation decision may later gate on, and neither ticket builds the other's half. [TKT-336](TKT-336-availability-bearer-threading.md) (`done`) fixed bearer threading on the blocks/overrides leg; this step's transport copies that threading pattern and changes no blocks/overrides behaviour. [TKT-331g](TKT-331g-async-post-activation-sync.md) and [TKT-331q](TKT-331q-provider-activated-nats-migration.md) (`done`, closed) own the `ProviderActivated` outbox→NATS delivery for post-activation embed/graph sync; this ticket touches neither the outbox, the event, nor the sync and does not reopen them.

## Scope

- In scope:
  - Wizard schedule-template step (new stage beside `AvailabilityStage` in `provider-join-wizard.tsx`, state in `lib/stores/provider-join-wizard.ts`): create + edit + list for `provider_schedules`, carrying `name`, `description`, `weekly_schedule` (Mon–Sun, day 0–6, each day's `slots` as `{start,end}` HH:MM ranges), `valid_from`, `valid_until`, `is_default`.
  - Server write path: the create/update RPC/handler over the existing `ProviderSchedule` model, tenant-scoped by the request's tenant context (never a caller-supplied tenant), with the JSONB shape validated server-side (day range, slot start<end, at most 7 day entries, no duplicate days).
  - Default-flag discipline: at most one `is_default` schedule per provider; marking a schedule default sets `providers.default_schedule_id` to it in the same transaction, honouring the same-provider FK invariant (`entity_id_convergence.go:205-211`). Clearing default leaves `default_schedule_id` null rather than pointing at a non-default row.
  - Window validation: `valid_until` absent or after `valid_from`; a schedule outside its window is stored but reported as not-yet/expired by the validation the step exposes (no booking-path enforcement — that is TKT-331n's decision to make).
- Out of scope / non-goals:
  - Blocks/overrides (already in the wizard via `AvailabilityStage`; TKT-336's bearer threading is consumed unchanged, never rewritten here).
  - Booking slot logic — `LoadSchedule` semantics, the slot engine, and `booking_slot_checker.go` are consumed as-is; wiring `weekly_schedule` into `LoadSchedule` is a separate decision owned by the availability lane, never this ticket.
  - [TKT-125 families](TKT-125-l1-client-root-key-booking-pii.md) — never reopened, never edited, never cited as a dependency.
  - Schema/migration changes: the model and template table exist; if implementation finds a column gap it stops and records it in the Decision log rather than hand-writing migration SQL (Go-first migration policy governs any follow-up).

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket / lane owns |
|---|---|---|
| `ProviderSchedule` model + `provider_schedules` table | The wizard write path (create/edit/list + validation + default discipline) | Availability lane owns the model and `LoadSchedule` semantics; this ticket writes rows only and changes neither |
| Wizard journey + `AvailabilityStage` | The new schedule-template stage and its state | [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md) owns the journey sequencing; [TKT-331n](TKT-331n-step6-profile-availability-obligation.md) owns the pre-booking obligation decision |
| Blocks/overrides transport (bearer threading) | Copying the pattern for the new leg | [TKT-336](TKT-336-availability-bearer-threading.md) (`done`) owns the landed blocks/overrides behaviour — consumed unchanged |
| `ProviderActivated` outbox + NATS delivery | Nothing — untouched, unmentioned in implementation | [TKT-331g](TKT-331g-async-post-activation-sync.md) / [TKT-331q](TKT-331q-provider-activated-nats-migration.md) (`done`, closed) — never reopened |
| `providers.default_schedule_id` FK target | Setting it in the same transaction as the default-flag write | Entity-ID convergence preflight (`entity_id_convergence.go`) owns the invariant; this ticket satisfies it, never weakens it |

## Implementation details

- **Write path (committed):** new schedule RPCs on the existing provider-journey service surface (`apps/core/internal/providerjourney/`), backed by a tenant-scoped Bun store over `ProviderSchedule`; tenant resolved from the request context exactly as the blocks/overrides legs do. No new table, no new model, no migration.
- **Weekly shape (committed):** JSONB array of `{day, slots}` entries, `day` 0–6 (0=Mon, matching the model comment at `tenant.go:340-341`), each slot `{start,end}` as `HH:MM` 24h strings with start<end; server rejects duplicate days, out-of-range days, malformed times, and inverted ranges with the generic invalid-argument shape the service already returns.
- **Default discipline (committed):** `is_default=true` on save clears `is_default` on the provider's other schedules and writes `providers.default_schedule_id` in the same transaction; `is_default=false` on the current default nulls `default_schedule_id`. Cross-provider `default_schedule_id` references remain impossible (the preflight's same-provider join is the invariant, mirrored by the transaction).
- **Window (committed):** `valid_until` nullzero means open-ended; non-null must be after `valid_from`. Validation is reported by the step's read/list leg as an `effective` flag; this ticket adds no booking-path gate.
- **Web step (committed):** one new stage component rendered by `provider-join-wizard.tsx` after `AvailabilityStage`, bearer threaded via the same `getCachedToken()` pattern the profile leg uses (`profile-form.tsx:69-77`), per TKT-336. No change to `AvailabilityStage` files.
- **Tests (committed):** hermetic store + handler tests (fake tenant-scoped store, no infra) covering shape validation, default switching, cross-provider refusal, and window edge cases; wizard spec cases for create/edit/default against the recorded API stub. No live-infra prerequisite — the scratch venue at port 15432 is used only if a tenant-DB integration case is needed, named in the Plan at implementation.

## Plan

1. Server write path: schedule RPCs + tenant-scoped Bun store + JSONB/window/default validation, hermetic tests.
2. Wizard schedule-template stage: new component + stage wiring + bearer threading, spec cases.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suites with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Top-level TKT-343 (availability lane), not a TKT-331 letter child | `provider_schedules` and its discovery semantics live in the availability lane (`TenantModels()`, TKT-149 availability DDL, TKT-342; `LoadSchedule` at `availability/ports.go:166`). A TKT-331 letter child would place the ticket inside ADR-040 intake sequencing, whose children scope to intake steps 1–8 and activation; this ticket is a wizard surface over an availability-owned model. TKT-331 is linked as the journey consumer, not the parent. | TKT-331r letter child — rejected: it would imply the intake parent owns the schedule model and could reopen the closed 331g/331q delivery scope by association. |
| 2026-11-10 | Priority P3 | Canonical band P3 = enabling work on an accepted decision: ADR-040 D7 wizard stages are decided, the model exists, and nothing is currently broken. Not P2 (no data-integrity risk in landed code — no existing path loses/corrupts schedule data, because no write path exists). Not P6+ (the step changes runtime behaviour once built). | P2 — rejected: no landed code is wrong today; the gap is a missing write surface, not a defect. |
| 2026-11-10 | `weekly_schedule` not wired into `LoadSchedule` | Discovery/booking semantics are the availability lane's contract and TKT-331n's obligation decision depends on them staying stable; changing slot loading inside a wizard-surface ticket would couple two close bars. The ticket stores and validates the template; consuming it in slot loading is a named follow-up for the owning lane. | Wiring the template into `LoadSchedule` in this ticket — rejected: scope creep into booking slot logic, explicitly out of scope. |
| 2026-11-10 | Reparented from TKT-343 to TKT-331r (lettered child of TKT-331) — supersedes the 2026-11-10 top-level family-choice row above | User ruling: the schedule-template step belongs to the provider-journey family, so this ticket moves under TKT-331 as its next-free lettered child (331q was highest at verification, 331p done — 331r). File renamed to `TKT-331r-provider-schedule-template-step.md`, Parent link and Files row updated, README index row mirrored, and parent subticket map row added; scope, ACs, and draft status unchanged. | Keeping top-level TKT-343 — rejected: the user ruling overrides the earlier availability-lane family choice recorded in the superseded row, which stands as historical record and is not rewritten. |

## Acceptance criteria

<!-- AC STANDARD (2xx+): one checkable outcome per AC, each with its own runnable pass bar. -->

- [ ] AC1: A schedule create persists a `provider_schedules` row with the exact weekly JSONB, window, and default flag — pass bar: `cd apps/core && go test ./internal/providerjourney/... -run TestScheduleCreate -count=1` → exit 0, test asserts the stored row's `weekly_schedule`, `valid_from`, `valid_until`, `is_default` equal the request.
- [ ] AC2: Malformed weekly shapes are rejected — pass bar: `cd apps/core && go test ./internal/providerjourney/... -run TestScheduleValidation -count=1` → exit 0, covering duplicate day, day out of 0–6, malformed HH:MM, inverted slot range, and `valid_until` before `valid_from`, each asserting a rejection with no row written.
- [ ] AC3: Marking a schedule default moves `providers.default_schedule_id` and clears other defaults — pass bar: `cd apps/core && go test ./internal/providerjourney/... -run TestScheduleDefaultSwitch -count=1` → exit 0, asserting exactly one `is_default` row and `default_schedule_id` pointing at it after the switch.
- [ ] AC4: A cross-provider default reference is refused — pass bar: `cd apps/core && go test ./internal/providerjourney/... -run TestScheduleCrossProviderRefused -count=1` → exit 0, asserting the write is refused and the preflight invariant (`entity_id_convergence.go:205-211`) would still hold.
- [ ] AC5: The wizard renders the schedule-template stage with create/edit/default and threads the bearer — pass bar: `cd apps/web && npx jest src/app/provider/join -t "schedule template" 2>&1 | tail -5` → exit 0, spec asserts create, edit, default-switch, and the `Authorization` header on the schedule calls.
- [ ] AC6: Blocks/overrides behaviour is unchanged — pass bar: `cd apps/web && npx jest src/app/provider/join -t "no weekly blocks yet" 2>&1 | tail -3` → exit 0, and `grep -rn "provider_schedules\|weekly_schedule" apps/web/src/app/provider/join/availability-form.tsx` → exit 1 (no matches: the blocks form does not reference schedule templates).
- [ ] AC7: The closed delivery tickets are untouched — pass bar: `grep -rln "ProviderActivated\|provider_activation_outbox" apps/core/internal/providerjourney/ apps/web/src/app/provider/join/` → exit 1 (no matches in this ticket's paths).
- [ ] AC8: Doc-integrity gate is green (FINAL gate, read-only) — pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, REGRESSION 0.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
go test ./internal/providerjourney/... -run 'TestSchedule' -count=1  → <exit 0 + summary>
npx jest src/app/provider/join -t "schedule template"                → <exit 0 + summary>
node scripts/gate-doc-integrity.mjs --quiet                          → <exit 0, REGRESSION 0>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- Product (TKT-331n) may rule a schedule mandatory pre-booking; if so, the enforcement gate lands on the booking path as TKT-331n's slice, not here — this ticket's stored template is the data that gate would read.
- If no write path for `provider_schedules` exists anywhere else either (verified at cut: zero web/gateway hits), the new RPC surface is net-new API — gateway route registration must be named in the Plan's step 1 at implementation, or the wizard cannot reach it.
- `valid_from`/`valid_until` are `time.Time` against a JSONB-carrying row; the step must render/parse them in the provider's timezone — naming that timezone source is an implementation detail to pin, not invent, at build time.

## Files touched (TKT-331r)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-331r-provider-schedule-template-step.md` | This ticket (cut as TKT-343, reparented to TKT-331r) | <SHA at landing> |
| `docs/tickets/README.md` | Index row mirrored (Type/Tags/Status/Priority) | <SHA at landing> |
| `docs/sessions/2026-11-10.md` | This cut's session section | <SHA at landing> |
