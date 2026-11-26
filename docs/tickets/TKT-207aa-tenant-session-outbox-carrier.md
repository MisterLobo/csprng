<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant booking-confirmed outbox carrier — same-transaction emit keyed by `booking_id`

- **Type:** feature
- **Priority:** P3
- **Tags:** database, backend, booking
- **Status:** draft
- **Responsible agent:** database-lead
- **Agents (lifecycle):** project-manager (author/cutter); database-modeling (implementer — model + migration, pending); backend-dev (implementer — booking emit, pending); backend-testing (testing, pending); backend-qa (QA, pending); database-lead (closer, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Depends on:** TKT-207 (parent), TKT-207ae (H5 — migration carrier must be named before SQL is authored), ADR-052 (user acceptance gates the family)
- **Depended on by:** TKT-207ab, TKT-207ac
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Governing ADR:** [ADR-052](../adr/ADR-052-live-session-ownership.md) D2 step 1, D3, D4, D10 — **`accepted` 2026-11-27** (user ruling); gates discharged

## Goal

A Go-first tenant outbox carrier keyed by `booking_id` carries the `HELD → CONFIRMED` event with `UNIQUE (booking_id)` and latest-event-wins upsert, so the booking lane emits exactly one row in the same tenant transaction as the confirmed transition, with server-derived tenant provenance. The model, its rendered up/down SQL, the parity gate and the ERD refresh land in one commit; ADR-051 D1 is preserved — no session row is written here. The relay/consumer in [TKT-207ab](TKT-207ab-live-session-trigger-consumer.md) then has a durable carrier to drain.

## Requirements

- **R1 — Go-first carrier and model≡SQL parity.** Define a `bun.BaseModel` outbox struct in `apps/core/internal/models/`, register it in `TenantModels()`, render the up/down SQL by the landed render-and-transcribe path (not a nonexistent `migrate diff` subcommand), and land model + SQL + ERD refresh in one commit. The tenant model/SQL parity gate must pass. Supersedes: none.
- **R2 — Same-transaction emit; workflow stays first writer.** The confirm transition and the outbox INSERT share one tenant transaction; a rolled-back transition rolls the row back, and no committed row exists for an unconfirmed booking. This emit writes no `tenant.sessions` row and adds no fourth signal type. Supersedes: none.
- **R3 — Latest-event-wins uniqueness.** `UNIQUE (booking_id)` with `ON CONFLICT (booking_id) DO UPDATE SET event_type, payload, attempts = 0, processed = false`, so confirm → cancel/reschedule collapses to one row carrying the latest event. Supersedes: none.
- **R4 — Server-derived provenance, no PII.** `RoutingTenant` is taken from the transaction's server-side tenant identity (the same authoritative source the booking write uses), never from a caller-supplied field or header; a caller-supplied tenant value is refused. Payload and logs carry only opaque ids — no full identifiers, secrets or PII. Supersedes: none.
- **R5 — ERD refreshed in the landing commit.** `docs/architecture/schema-erd.md` is updated from the model + SQL in the same commit (migration-policy same-commit obligation). Supersedes: none.
- **By addition (2026-11-27) — R1 reconciliation with the AC1/AC6 split (technical B3, non-blocking).** R1's sentence "The tenant model/SQL parity gate must pass" stays byte-identical as landed law. At pure HEAD the exact AC1 parity bar is RED for PRE-EXISTING, load-bearing parity-list omissions owned by TKT-316o and disclosed at `TKT-316o:168` (`market_wrapped_api_key` table, `price_changes.currency`, `price_changes.interval`, `price_changes.unit_amount_minor`, `providers.session_price_minor`); that row rejects adding those migrations to the parity list, and this ticket neither repairs nor re-litigates them. R1's parity clause is therefore discharged at close by AC6 (the `booking_id` carrier in the implementer's new model + rendered up SQL), with AC1 byte-identical and ticked at close only on AC6's green evidence under the TKT-155g precedent recorded in the decision row below. AC12/AC13 extend the same split to the renderer's reach into existing schemas and the `.down.sql` half. No Requirement line, AC box, decision row or note above is rewritten; this is a disclosed precondition, not a gate this cutter lane runs.

## Background / context

ADR-052 D1 chooses the event-driven chain over a 30-minute scan; D2 step 1 pins the very first hop: the booking lane writes `HELD → CONFIRMED` and inserts one outbox row **in the same tenant transaction**, carrying the server-resolved `RoutingTenant` and the opaque booking id. D3 requires `UNIQUE (booking_id)` with an upsert that collapses confirm → cancel/reschedule, and D4 lists `RoutingTenant` provenance as an owed verification bar with a negative test. D10 keeps confirmation triggers on JetStream and leaves money/saga timers in Temporal. The user's final ruling **preserves ADR-051 D1**: the workflow, not this emit or the consumer, is the first writer of `tenant.sessions` — only the trigger changes.

Landed seams this ticket reuses, resolved by symbol (the PM lane found several line-number pins in ADR-052 stale, so symbols are authoritative here):

- `apps/core/internal/booking/service.go` → `EventBookingConfirmed`, `EventBookingReleased` and `transitionEventName` — the action event is mapped from the **target state**; a typo would silently drop the event.
- `apps/core/internal/booking/audit_seam.go` → the `booking.confirmed` / `booking.cancelled` action recorder — the same-transaction audit precedent.
- `apps/core/internal/models/audit_bun.go` → `AuditLogOutbox` (`bun:"table:audit_log_outbox"`, `RoutingTenant`, `UniqueConstraints()` on `audit_log_id`) — the transactional-outbox precedent (ADR-009).
- `apps/core/internal/models/provider_activation_outbox.go` → `ProviderActivationOutbox` (`UNIQUE(provider_id)`, `ON CONFLICT DO NOTHING`, `dead_letter`) — the unique-carrier precedent.
- `apps/core/internal/provision/tenant_tables_test.go` → `TestTenantModelsParityWithTenantTemplate` (uses `ddlparity.FromBun`) — the executable model≡SQL parity carrier named by ADR-052's context.
- `apps/core/cmd/migrate/main.go` → the cobra subcommands `up`, `down`, `fresh`, `status`, `one`, `up-to` — there is **no** `migrate diff` subcommand; [TKT-207ae](TKT-207ae-migration-policy-carrier-truth.md) (H5) resolves the policy text before this ticket authors its migration.

The new SQL is transcribed in the shape of `apps/core/migrations/000028_bookings_session_nullable.up.sql` (render-and-transcribe + `WHY` comment + `.down.sql`), never hand-written.

- **By addition (2026-11-27) — correction to the `audit_seam.go` precedent line above.** That line calls the `booking.confirmed` recorder a same-transaction precedent; at this HEAD it is a post-commit port/mapping — `Service.providerTransition` calls `s.auditTransition` only AFTER `s.store.Transition` has returned (`service.go:877-904`), and the seam carries no transaction handle. The real same-transaction precedent is `AuditLogOutbox` in `apps/core/internal/models/audit_bun.go:40-63`: its audit-log row and outbox row are inserted in one transaction (ADR-009), with `UniqueConstraints()` on `audit_log_id`. The original line stays byte-identical as landed history; this bullet is authoritative for the same-transaction carrier precedent.

## Scope

- In scope:
  - The new outbox model struct, its `TenantModels()` registration, its rendered `.up.sql` / `.down.sql`, the parity gate run, and the ERD refresh — all in one commit.
  - The booking-lane emit inside the `HELD → CONFIRMED` transition: one upsert of the outbox row in the same tenant transaction, with server-derived `RoutingTenant`.
  - The `UNIQUE (booking_id)` carrier reaching **existing** tenant schemas through a UNIQUE-capable renderer seam (`apps/core/internal/models/availability.go` → `TableIndex`; `models/tenant.go` → `tenantExtraIndexes`, `createIndexSQL`, `ensureTenantIndexes`) — no write where the constraint is absent.
  - Hermetic tests for same-transaction rollback, upsert collapse, and provenance with its negative case.
- Out of scope / non-goals:
  - The JetStream relay, the NATS consumer, the async job and the `ExecuteWorkflow` call — owned by [TKT-207ab](TKT-207ab-live-session-trigger-consumer.md) (this ticket only produces the carrier row).
  - Cancellation/reschedule **behavior** and session end/re-arm — owned by [TKT-207ac](TKT-207ac-booking-session-reconciliation.md); this ticket owns only the shared outbox carrier and the confirm emit, and pins the event-type vocabulary it consumes (see Implementation details).
  - Any `tenant.sessions` write, fourth signal type, participant binding or mint enforcement — ADR-051 D1 preserved; ADR-052 D5 is STANDING-only and no ADR-022b amendment is owed.
  - Join-only UI and near-slot visibility — [TKT-207ad](TKT-207ad-join-only-near-slot-ui.md).
  - Editing `migration-policy.md` or `cmd/migrate` — [TKT-207ae](TKT-207ae-migration-policy-carrier-truth.md) (H5) owns that; no CLI change here.
  - Migrating the `sessions.booking_id` unique pin — that belongs to the workflow slice (TKT-207z / H2), not this carrier.

### Boundary table

| Interface consumed | This ticket's half | Owning ticket's half |
| ------------------ | ------------------ | -------------------- |
| `booking` confirm transition (`service.go` → `transitionEventName`, `EventBookingConfirmed`) | Add the outbox upsert in the same transaction; keep the target-state mapping and event name byte-identical | `audit_seam.go`'s `booking.confirmed` recorder and the state machine stay unchanged |
| Tenant outbox pattern (`AuditLogOutbox`, `ProviderActivationOutbox`) | New `booking_id`-keyed struct + renderer registration + SQL | The two precedent models are read-only references; no edit |
| Tenant schema materialization (`models/tenant.go` → `ensureTenantIndexes`) | Extend the renderer so `UNIQUE (booking_id)` reaches existing schemas; refuse the write where absent | `EnsureTenantSchema` orchestration itself is unchanged |
| Migration carrier (`cmd/migrate`, `migration-policy.md`) | Render-and-transcribe the SQL after H5 names the carrier | H5/TKT-207ae corrects the policy text; the CLI subcommand set is untouched |
| **By addition (2026-11-27) — real transaction seam (`service.go:810` → `bun_store.go:688,708` `withTenant` closure)** | Place the outbox upsert inside the confirmed-transition `withTenant` closure, or in a NEW tenant-scoped store method called with that closure's `tx` and validated server-derived `kid`/resolved schema; no new public parameter or request field | `Service.providerTransition`'s public signature, the state machine and `withTenant` orchestration stay unchanged; the earlier "handler with tx already open" pin above is SUPERSEDED by this row by addition |

## Implementation details

- **Struct** — `apps/core/internal/models/booking_confirmed_outbox.go`, type `BookingConfirmedOutbox`, `bun:"table:booking_confirmed_outbox"`. Fields mirror the two precedent outboxes: `ID uuid.UUID` (`pk`, `gen_random_uuid()`), `BookingID uuid.UUID` (`booking_id,notnull,unique,type:uuid`), `RoutingTenant string` (`tenant_id,notnull,type:text`), `EventType string` (`event_type,notnull,type:text`), `Payload []byte` (`payload,notnull,type:jsonb`), `Attempts int32`, `Processed bool`, `ProcessedAt *time.Time`, `LastError *string`, `DeadLetter bool`, `CreatedAt time.Time`. `UniqueConstraints()` returns `[][]string{{"booking_id"}}`.
- **Event-type vocabulary (pinned, no new constant)** — `event_type` is the booking action event name: `EventBookingConfirmed` (`"BookingConfirmed"`) for the confirm/reschedule case and `EventBookingCancelled` (`"BookingCancelled"`) for cancellation; both constants already exist (`service.go` → `EventBookingConfirmed`, `saga.go` → `EventBookingCancelled`). A **reschedule re-emits `BookingConfirmed` with the updated opaque slot in the payload** — no `BookingRescheduled` constant is invented, and the workflow re-reads the authoritative booking row at timer fire (ADR-052 D3). This is the decision that lets one `UNIQUE (booking_id)` row collapse confirm → cancel/reschedule without widening ADR-051's closed signal set.
- **Payload shape** — JSON object with only opaque `booking_id` and the tenant id plus the event's slot fields as read from the authoritative booking row. No participant PII, no full identifiers, no secrets. Log lines carry tenant-scoped metadata only.
- **Upsert** — `ON CONFLICT (booking_id) DO UPDATE SET event_type = EXCLUDED.event_type, payload = EXCLUDED.payload, attempts = 0, processed = false`. `DO NOTHING … RETURNING` is rejected (zero rows on conflict; ADR-052 round-1 defect).
- **Transaction seam** — the upsert is called from the existing `HELD → CONFIRMED` handler with the transaction handle already open there; `RoutingTenant` is read from that transaction's server-side tenant identity, never from the request/header. No new public parameter is added to the transition API for tenant id.
- **Renderer seam** — extend `apps/core/internal/models/availability.go` → `TableIndex` (fields `Table`, `Name`, `Columns`) with a UNIQUE capability, and register the index through `models/tenant.go` → `tenantExtraIndexes()` / `createIndexSQL` / `ensureTenantIndexes`. The consumer must not write where the constraint is absent; the fail-closed refusal at session-create time belongs to the workflow's `CreateSession` activity (ADR-052 round-3 actor correction), not to this emit.
- **Boundary** — consumed interfaces and their split are in the Scope boundary table; no contract decision is left to the implementer.
- **By addition (2026-11-27) — transaction seam CORRECTION (REACH); this SUPERSEDES the earlier "existing HELD → CONFIRMED handler with the transaction handle already open" pin above, which is not a carrier at this HEAD.** `Service.providerTransition` (`apps/core/internal/booking/service.go:810`) has no `bun.Tx`; `withTenant` is not called there. The transaction is opened inside `BunStore.Transition` (`apps/core/internal/booking/bun_store.go:688`) by `s.withTenant(ctx, kid, func(ctx context.Context, tx bun.Tx) error { ... })` at `bun_store.go:708`; `withTenant` (`bun_store.go:382-411`) validates `kid`, resolves the tenant schema from the server-side resolver, and runs the closure in `RunInTx`. The outbox upsert therefore belongs in a NEW tenant-scoped store method invoked with that closure's `tx` and server-derived `kid`/resolved schema, or directly inside `BunStore.Transition`'s `withTenant` closure on the confirmed transition after its status write succeeds and before the closure returns. `RoutingTenant` is taken from that validated server-side identity; no new public parameter and no new request/header field is introduced for tenant id. The earlier pin is retained as landed text but is not executable as written; this bullet is the authoritative seam.

## Prerequisites

- **ADR-052 acceptance** (user-only; ADR is `reviewed`, on HOLD). No implementation lands before acceptance.
- **By addition (2026-11-27) — ADR-052 HOLD discharged; the original bullet above stays as landed history.** The user ruled 2026-11-27 that ADR-052 is `accepted` (verbatim: "ok accept ADR then begin 207ae/aa/ab/z in sequence"); the architect recorded it at commits `03b62a9a` (ADR status + decision row) and `70d7e7bb` (session record), and this ticket's header now reads `accepted`. This discharges the ADR-acceptance gate only; **H2** remains a separate gate and dispatch remains the user's explicit ruling. This bullet supplements the original by addition — the original `reviewed`/HOLD text is not rewritten or removed, because it is landed cut-time history.
- **H2** — TKT-207z AC re-pointing plus the two-lane draft pre-flight at one HEAD must clear before this family is dispatched; this ticket's own pre-flight is not run at cut.
- **H5** — [TKT-207ae](TKT-207ae-migration-policy-carrier-truth.md) resolves the `migrate diff` drift; this ticket is **blocked by H5** for its migration artifact. Do not author the SQL until the carrier is named there.
- **No live infra is required for the bars below** — the parity test and the hermetic booking tests use fake seams, so they run with no DSN and no NATS. If a lane needs manual iteration against Postgres, use the sanctioned scratch venue at `localhost:15432` (role `csprngtest_app`, NOSUPERUSER/NOBYPASSRLS), never port 5432; STOP LINE: if unreachable, record the exact missing port and continue with the hermetic bars only — never improvise access.
- **By addition (2026-11-27) — H5 DISCHARGED; the original H5 bullet above stays byte-identical as landed cut-time text.** H5 was closed with TKT-207ae at commit `10c68513` (`docs(tickets): close TKT-207ae migration-policy carrier truth`); the migration carrier is named and the SQL authoring block is historical, not open. This note discharges no other gate: H2 and dispatch remain separate, and this lane runs no pre-flight, promotion or implementation.

## Plan

1. After ADR-052 acceptance and H5, cut the model struct and `TenantModels()` registration; render the `.up.sql`/`.down.sql` by the landed path; refresh the ERD; commit model + SQL + ERD together.
2. Add the same-transaction upsert at the `HELD → CONFIRMED` handler; add hermetic tests for rollback, upsert collapse and provenance with its negative case; run the parity gate.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut under TKT-207 as lettered child `207aa`, status `draft` | User ruled the ADR-052 implementation family belongs under the existing 207 parent, not a new 407. Double-letter suffixes are within the five-letter bound enforced by `scripts/gate-ticket-uniqueness.mjs` (the `TKT-199abcde` boundary case) and already used by `TKT-316aa`. | New standalone 407 parent — rejected by user ruling; single-letter `207a`–`207z` reuse — rejected: all are taken. |
| 2026-11-27 | `booking_id` is the carrier key with `UNIQUE` + upsert, not a deterministic `gen_random_uuid()`-replacing PK | ADR-052 D3: one row per booking, latest event wins, and every `session_id` reference stays on the existing PK convention. The deterministic-PK option rewrites the whole convention. | Deterministic PK from `booking_id` — rejected: rewrites `gen_random_uuid()` and every reference. |
| 2026-11-27 | Reschedule re-emits `BookingConfirmed`; no new `BookingRescheduled` constant | The workflow re-reads the authoritative booking row at timer fire, so a reschedule needs no new signal or event constant; the latest-event upsert already carries the updated slot. A fourth constant would widen a closed vocabulary without a consumer. | New `BookingRescheduled` event type — rejected: inventing a contract the workflow does not consume. |
| 2026-11-27 | `RoutingTenant` from the transaction's server-side identity; caller-supplied tenant refused | ADR-052 D4 marks provenance `verify` and owes an assertion + negative test. The two landed outbox models carry `RoutingTenant` but no write site proves server-side provenance; this ticket closes that bar. | Trusting a request header/field — rejected: tenant confusion and an authz bypass on a cross-tenant trigger path. |
| 2026-11-27 | Render-and-transcribe + parity gate, not `migrate diff` | `cmd/migrate` exposes only `up/down/fresh/status/one/up-to`; the policy's `migrate diff` claim is the H5 drift. The landed `000028` precedent and `TestTenantModelsParityWithTenantTemplate` are executable today. | Calling a nonexistent `migrate diff` — rejected: the command does not exist; hand-written dev SQL — rejected: model≡SQL drift. |
| 2026-11-27 | No session write and no participant binding in this ticket | ADR-051 D1 is preserved by the user's final ruling; the workflow writes `tenant.sessions`. ADR-052 D5 keeps mint STANDING-only and owes no amendment, so no binding/mint ticket is cut. | Consumer/emit as first writer — rejected: would supersede a preserved accepted decision. |
| 2026-11-27 | By addition: ADR-052 is `accepted` (user ruling 2026-11-27); this ticket's header was stale at `reviewed`/HOLD at cut | The user accepted ADR-052 with the verbatim message "ok accept ADR then begin 207ae/aa/ab/z in sequence"; the architect recorded it at commits `03b62a9a` (ADR status + decision row) and `70d7e7bb` (session record). TKT-207ae recorded the same discharge first at `ddcc8c66`; this row follows that precedent for the remaining family children. A reviewer reading the stale `reviewed`/HOLD gate state would return a STALE pre-flight finding and block promotion, so the header clause and a by-addition Prerequisites note are corrected now while the original cut-time text and all prior rows stay byte-identical. Status stays `draft`; no AC is ticked and this cutter lane runs no pre-flight, promotion or dispatch. | Rewrite the stale header/bullet in place — rejected: append-only discipline, and a rewrite destroys the landed cut-time text the pre-flight lanes grade; ignore the stale line — rejected: a reviewer would read a false gate state, the 207ae pass-1 STALE blocker; promote before pre-flight — rejected: promotion needs both read-only lanes ACCEPT at one HEAD, and dispatch remains the user's explicit ruling. |
| 2026-11-27 | By addition: AC1 is SUPERSEDED by NEW AC6 at the close bar; AC1 stays byte-identical and is ticked at close only on AC6's green evidence | AC1's exact bar was RED at pure HEAD `eb3ed4bf1` for PRE-EXISTING load-bearing parity-list omissions owned by TKT-316o, whose decision row at `TKT-316o:168` rejects adding those migrations to the parity list; it also compares no UNIQUE constraints, so it cannot verify this ticket's carrier. AC6 is one executable outcome pinned to the paths this implementer creates (new model + rendered `.up.sql`) with positive file guards. TKT-155g precedent: a superseded bar stays as landed text and its box is ticked only on the replacement's green evidence. The red parity state is a DISCLOSED precondition, not a blocker for this draft fix set, and is not repaired here. | Rewrite AC1 in place — rejected: append-only and destroys landed bar text; add the unparseable migrations to the parity list — rejected: TKT-316o owner ruling, load-bearing omissions; leave AC1 as the sole carrier bar — rejected: vacuous for `UNIQUE (booking_id)`. |
| 2026-11-27 | By addition: the real transaction seam is `BunStore.Transition`'s `withTenant` closure, SUPERSEDING the earlier "handler with tx already open" pin | `Service.providerTransition` (`service.go:810`) has no `bun.Tx`; `BunStore.Transition` (`bun_store.go:688`) opens it via `withTenant` at `bun_store.go:708`, which validates the server-derived `kid`, resolves the schema server-side, and exposes `tx` inside the closure. The upsert belongs there or in a new tenant-scoped store method taking that `tx` and identity; no new public parameter or request field is introduced. An Implementation-details bullet and a boundary-table row now name this carrier; the old pin is retained byte-identically. | Keep the handler seam — rejected: no transaction handle exists there; add a tenant request field or public parameter — rejected: provenance bypass and contract drift; edit the old pin — rejected: append-only. |
| 2026-11-27 | By addition — correction to the `eb3ed4bf1` decision row above: the header metadata freshness update WAS correct; the earlier prose was imprecise | That row says "Rewrite the stale header/bullet in place — rejected"; what was rejected was rewriting landed NARRATIVE (the Prerequisites bullet, decision rows, risk lines). The `- **Governing ADR:**` clause is live gate metadata, not history: leaving `reviewed`/HOLD there after the user's acceptance would show every pre-flight reader a false gate state. `eb3ed4bf1` refreshed only that clause and appended the note and row; all cut-time bytes stayed intact. This correction is by addition, so the prior row is untouched. | Delete or reword the `eb3ed4bf1` row — rejected: append-only; restore the stale header clause — rejected: false gate state; treat a metadata refresh as a history rewrite — rejected: different byte classes. |
| 2026-11-27 | By addition — PASS-1 FIX SET landed for both draft pre-flight HOLDs, cutter scope only | Technical lane (`database-lead`, C+) returned MECHANIC (AC1 red / no UNIQUE check), REACH (nonexistent tx seam) and STALE (H5 discharged, post-commit audit precedent) findings; lifecycle lane (`database-qa`, C+) returned EXPRESS (compound AC2/AC4), STALE (H5 and ADR HOLD discharged) and MECHANIC (imprecise `eb3ed4bf1` prose) findings. Every closure here is an appended AC, note, row or correction; no existing byte, AC box, index row or Status changed. AC6/AC7/AC8 were measured RED at HEAD for deliverable absence, not command syntax. Status stays `draft`; no pre-flight, promotion, dispatch, close or push was performed by this lane. | Rewrite the ticket in place — rejected: append-only discipline; ignore the two HOLDs — rejected: a draft with failing bars is never dispatched; promote before re-review — rejected: promotion needs both lanes ACCEPT at one HEAD and dispatch is the user's separate ruling. |
| 2026-11-27 | By addition — PASS-2 FIX SET landed for both draft pre-flight HOLDs (technical `database-lead` B+, lifecycle `database-qa` B); cutter scope only | Both lanes returned VACUOUS GREEN (blocking): AC2/AC3/AC4 are bare `go test -run` bars that exit 0 with `[no tests to run]` when the named test does not exist. The technical lane also returned a blocking B2 (no bar for the UNIQUE carrier reaching EXISTING tenant schemas through the renderer, nor for the `.down.sql` half) and a non-blocking B3 (R1's parity sentence unreconciled with the AC1/AC6 split and the `TKT-316o:168` disclosed state). AC9/AC10/AC11 use the same guarded PASS-line shape as AC7/AC8, one per named test, and by addition SUPERSEDE AC2/AC3/AC4 at the close bar; the originals stay byte-identical and are ticked only on the guarded evidence (TKT-155g). AC12 pins the renderer seam plus the unique field in the implementer-created model and its `tenant.go` registration; AC13 pins `*_booking_confirmed_outbox.down.sql` with a `DROP TABLE`/`DROP INDEX` outcome. All five bars were executed at HEAD and are RED for deliverable absence only, with needle discrimination proven on readable fixtures outside the repo. The R1 note, this row and the Verification note are additions; Status stays `draft`, every AC box stays unticked, and this lane runs no pre-flight, promotion, dispatch, close or push. | Rewrite AC2/AC3/AC4 in place — rejected: append-only discipline, and it destroys the landed bar text the lanes grade; promote on the vacuous bars — rejected: `go test -run` exits 0 with `[no tests to run]`, so the draft would be dispatched on three false greens; ignore the unbarred renderer deliverable and `.down.sql` — rejected: the B2 HOLD is blocking and the artifacts would land unverified; repair the TKT-316o parity list to turn AC1 green — rejected: `TKT-316o:168` owner ruling on load-bearing omissions. |

## Acceptance criteria

- [ ] **AC1 — Tenant model/SQL parity passes with the new carrier (R1).** Pass bar: `cd apps/core && go test ./internal/provision -run '^TestTenantModelsParityWithTenantTemplate$' -count=1 -v` → exit 0, `--- PASS: TestTenantModelsParityWithTenantTemplate` in output.
- [ ] **AC2 — Emit shares the confirm transaction and writes no session row (R2).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestConfirmedOutboxSameTransaction$' -count=1 -v` → exit 0, `--- PASS: TestConfirmedOutboxSameTransaction` in output (hermetic test: rolled-back transition leaves no outbox row, committed transition leaves exactly one, and no `tenant.sessions` insert occurs).
- [ ] **AC3 — Latest event wins on one row per booking (R3).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestConfirmedOutboxUpsertLatest$' -count=1 -v` → exit 0, `--- PASS: TestConfirmedOutboxUpsertLatest` in output (confirm → cancel → reschedule leaves one row with the last `event_type`/`payload` and `attempts = 0`, `processed = false`).
- [ ] **AC4 — Provenance is server-derived and a caller tenant is refused (R4).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestConfirmedOutboxRoutingTenantProvenance$' -count=1 -v` → exit 0, `--- PASS: TestConfirmedOutboxRoutingTenantProvenance` in output (positive: `RoutingTenant` equals the transaction's server identity; negative: a caller-supplied tenant is refused and no row lands).
- [ ] **AC5 — ERD refreshed in a `Refs: TKT-207aa` landing commit (R5).** Pass bar: `test -n "$(git log --format='%H' --grep='Refs: TKT-207aa')" && git log --format='%H' --grep='Refs: TKT-207aa' | xargs -I{} git diff --name-only {}^! -- docs/architecture/schema-erd.md | grep -Fq 'schema-erd.md' && echo OK` → exit 0, output `OK`.

- [ ] **AC6 — The `booking_id` carrier is present in the new model AND the rendered up SQL (R1, R3).** Pass bar (single outcome `OK`): `cd apps/core && test -f internal/models/booking_confirmed_outbox.go && f=$(ls migrations/*_booking_confirmed_outbox.up.sql 2>/dev/null | head -1) && test -n "$f" && awk '/func \(BookingConfirmedOutbox\) UniqueConstraints\(\)/,/^}/' internal/models/booking_confirmed_outbox.go | grep -Fq '"booking_id"' && grep -Eqi 'UNIQUE[[:space:]]*\([[:space:]]*booking_id[[:space:]]*\)' "$f" && echo OK` → exit 0, output `OK`. This bar ACTUALLY checks this ticket's carrier; it SUPERSEDES AC1 by addition (AC1 stays byte-identical, and is ticked at close only on this bar's green evidence, per TKT-155g).
- [ ] **AC7 — The confirmed emit writes no `tenant.sessions` row (R2).** Pass bar: `cd apps/core && out=$(go test ./internal/booking -run '^TestConfirmedOutboxWritesNoSessionRow$' -count=1 -v 2>&1) && printf '%s\n' "$out" && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestConfirmedOutboxWritesNoSessionRow' && echo OK` → exit 0, output includes `--- PASS: TestConfirmedOutboxWritesNoSessionRow` and final `OK`. The `PASS`-line guard prevents a vacuous green when no test matches.
- [ ] **AC8 — A caller-supplied tenant is refused and no row lands (R4).** Pass bar: `cd apps/core && out=$(go test ./internal/booking -run '^TestConfirmedOutboxRejectsCallerTenant$' -count=1 -v 2>&1) && printf '%s\n' "$out" && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestConfirmedOutboxRejectsCallerTenant' && echo OK` → exit 0, output includes `--- PASS: TestConfirmedOutboxRejectsCallerTenant` and final `OK`. The `PASS`-line guard prevents a vacuous green when no test matches.
- **By addition (2026-11-27) — AC1/AC6 split.** AC1 is byte-identical and SUPERSEDED by AC6 by addition; AC1 and AC6 TOGETHER carry the parity/carrier split. AC1's box is ticked at close only on AC6's green evidence (TKT-155g precedent). AC1's red-at-HEAD state is a DISCLOSED precondition owned by TKT-316o, not a blocker.
- **By addition (2026-11-27) — AC2/AC7 split.** AC2 is byte-identical; AC2 (one shared transaction) and AC7 (no session row) TOGETHER carry the split, each with its own distinct named test.
- **By addition (2026-11-27) — AC4/AC8 split.** AC4 is byte-identical; AC4 (server-derived provenance) and AC8 (caller tenant refused) TOGETHER carry the split, each with its own distinct named test.

- [ ] **AC9 — Emit shares the confirm transaction, guarded (R2).** Pass bar: `cd apps/core && out=$(go test ./internal/booking -run '^TestConfirmedOutboxSameTransaction$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestConfirmedOutboxSameTransaction' && echo OK` → exit 0, final output `OK` with `--- PASS: TestConfirmedOutboxSameTransaction` in the captured test output. The `PASS`-line guard fails a `[no tests to run]` build, so this is the guarded replacement for AC2; AC2 stays byte-identical and its box is ticked at close only on this bar's green evidence (TKT-155g).
- [ ] **AC10 — Latest event wins on one row per booking, guarded (R3).** Pass bar: `cd apps/core && out=$(go test ./internal/booking -run '^TestConfirmedOutboxUpsertLatest$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestConfirmedOutboxUpsertLatest' && echo OK` → exit 0, final output `OK` with `--- PASS: TestConfirmedOutboxUpsertLatest` in the captured test output. The `PASS`-line guard fails a `[no tests to run]` build, so this is the guarded replacement for AC3; AC3 stays byte-identical and its box is ticked at close only on this bar's green evidence (TKT-155g).
- [ ] **AC11 — Provenance is server-derived and a caller tenant is refused, guarded (R4).** Pass bar: `cd apps/core && out=$(go test ./internal/booking -run '^TestConfirmedOutboxRoutingTenantProvenance$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestConfirmedOutboxRoutingTenantProvenance' && echo OK` → exit 0, final output `OK` with `--- PASS: TestConfirmedOutboxRoutingTenantProvenance` in the captured test output. The `PASS`-line guard fails a `[no tests to run]` build, so this is the guarded replacement for AC4; AC4 stays byte-identical and its box is ticked at close only on this bar's green evidence (TKT-155g).
- [ ] **AC12 — UNIQUE carrier reaches EXISTING tenant schemas through the renderer seam (R1, R3).** Pass bar (single outcome `OK`): `cd apps/core && m=internal/models/booking_confirmed_outbox.go && t=internal/models/tenant.go && test -f "$m" && grep -Eq 'TableIndex|tenantExtraIndexes|createIndexSQL|ensureTenantIndexes' "$m" && grep -Eq 'unique|Unique' "$m" && grep -Fq 'booking_confirmed_outbox' "$t" && echo OK` → exit 0, output `OK`. The positive file guard, the renderer-seam needle and the unique-field needle are absent at HEAD; the `tenant.go` registration is what lets `ensureTenantIndexes` carry the unique carrier to already-materialized tenant schemas, with no write where the constraint is absent (the fail-closed refusal at session-create time belongs to the workflow's `CreateSession`, not to this emit).
- [ ] **AC13 — Rendered `.down.sql` counterpart exists and drops the carrier (R1).** Pass bar (single outcome `OK`): `cd apps/core && f=$(ls migrations/*_booking_confirmed_outbox.down.sql 2>/dev/null | head -1) && test -n "$f" && grep -Eqi 'DROP[[:space:]]+(TABLE|INDEX)' "$f" && echo OK` → exit 0, output `OK`. The path and the `DROP` needle are absent at HEAD; the `up.sql` half is AC6's bar and stays unchanged.
- **By addition (2026-11-27) — AC2/AC9, AC3/AC10, AC4/AC11 splits.** AC2, AC3 and AC4 stay byte-identical and are SUPERSEDED by AC9, AC10 and AC11 respectively at the close bar: their original bare `go test -run` bars exit 0 with `[no tests to run]`, so only the guarded bars carry evidence. Each original box is ticked at close only on its guarded replacement's green evidence (TKT-155g precedent); all six boxes stay unticked in this draft.
- **By addition (2026-11-27) — AC6/AC12/AC13 carrier split.** AC6 checks the implementer's new model + rendered up SQL, AC12 checks the renderer's unique reach into existing tenant schemas, and AC13 checks the down SQL; each is a single-outcome `OK` bar pinned to paths this implementer creates.

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |

## Verification

Cut-time baseline probes (repo root, 2026-11-27):

```
grep -n 'type AuditLogOutbox struct' apps/core/internal/models/audit_bun.go  → hit (precedent)
grep -n 'EventBookingConfirmed' apps/core/internal/booking/service.go        → hit (precedent)
grep -n 'func TestTenantModelsParityWithTenantTemplate' apps/core/internal/provision/tenant_tables_test.go → hit (parity carrier)
grep -n 'Use:' apps/core/cmd/migrate/main.go → up/down/fresh/status/one/up-to only; no diff subcommand
```

Implementation runs the five AC bars above and pastes their outputs here; QA rows are filed under `## Audit`.

**By addition (2026-11-27) — PASS-1 RED-at-HEAD measurements of the three NEW bars (repo root, HEAD `eb3ed4bf1`, hermetic, no DSN/NATS):**

```
AC6 (new carrier bar)      exit 1  at the positive file guard: internal/models/booking_confirmed_outbox.go absent at HEAD.
                           Needle-discrimination probe on readable scratch fixtures outside the repo, same bar shape:
                           paths readable + both needles absent -> exit 1; model UniqueConstraints() = {{"booking_id"}}
                           and up.sql "UNIQUE (booking_id)" -> "OK" exit 0. The failure at HEAD is deliverable
                           absence, NOT a command syntax error, and the bar is not vacuously green.
AC7 (no-session-row test)  exit 1  go test ./internal/booking -run '^TestConfirmedOutboxWritesNoSessionRow$' builds
                           green and prints "[no tests to run]"; the '--- PASS:' guard is the failing step because
                           the named test does not exist at HEAD. No compile error.
AC8 (caller-tenant test)   exit 1  same shape: "[no tests to run]" with a green build; the
                           '--- PASS: TestConfirmedOutboxRejectsCallerTenant' guard fails on the absent test.
AC1 (DISCLOSED, not fixed) exit 1  the exact AC1 parity bar is RED at pure HEAD with pre-existing findings:
                           market_wrapped_api_key (table), price_changes.currency, price_changes.interval,
                           price_changes.unit_amount_minor, providers.session_price_minor. Owner TKT-316o;
                           TKT-316o:168 rejects adding those migrations to the parity list as load-bearing
                           omissions. Recorded as a disclosed precondition; AC1 is SUPERSEDED by AC6, not repaired.
```

All three new bars are RED for missing deliverables only; none was RED for a parse error or a missing toolchain. No AC box was ticked and no gate result is claimed by this PM cutter lane.

**By addition (2026-11-27) — PASS-2 RED-at-HEAD measurements of AC9–AC13 (repo root, HEAD `e889f366c`, hermetic, no DSN/NATS; the sentence above describes the pass-1 AC6–AC8 set):**

```
AC9  (TestConfirmedOutboxSameTransaction)          go test exit 0, "testing: warning: no tests to run" + "ok ... [no tests to run]";
                                                    '--- PASS:' guard exit 1 → BAR RED (deliverable-absent test, no compile error).
AC10 (TestConfirmedOutboxUpsertLatest)              go test exit 0, same "[no tests to run]" build; guard exit 1 → BAR RED.
AC11 (TestConfirmedOutboxRoutingTenantProvenance)   go test exit 0, same "[no tests to run]" build; guard exit 1 → BAR RED.
AC12 (renderer reach)                               exit 1 at `test -f internal/models/booking_confirmed_outbox.go` ("No such file or
                                                    directory"); `grep -Fq booking_confirmed_outbox internal/models/tenant.go` exit 1.
                                                    Needles TableIndex/tenantExtraIndexes/createIndexSQL/ensureTenantIndexes,
                                                    unique|Unique, and the tenant.go registration are absent from the deliverable
                                                    paths at HEAD; the seam names exist only in the renderer's own files, which
                                                    this bar does not match.
AC13 (.down.sql)                                    exit 1 at `test -n "$f"`: the glob migrations/*_booking_confirmed_outbox.down.sql
                                                    matches nothing and `git ls-tree HEAD apps/core/migrations` has no such entry,
                                                    so the DROP (TABLE|INDEX) needle has no carrier.
```

Needle-discrimination probes on readable fixtures outside the repo (same bar bodies with fixture paths substituted): needles absent → exit 1 for AC12 and AC13; renderer-seam + unique-field + `tenant.go` registration needles present → `OK` exit 0; down.sql carrying `DROP TABLE`/`DROP INDEX` → `OK` exit 0; a `--- PASS: TestConfirmedOutboxSameTransaction` line in captured test output → guard exit 0. Every bar is RED at HEAD for deliverable absence only — none for a parse error, shell syntax error or missing toolchain — and no AC box was ticked by this cutter lane.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-27 | project-manager | Cut: ticket authored, Status draft, P3 | AC1–AC5 written with command pass bars; 6 decision rows seeded; prerequisites name H5 |

## Files touched (TKT-207aa)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-207aa-tenant-session-outbox-carrier.md` | 2026-11-27 | (pending) |
| `docs/tickets/README.md` (index row) | 2026-11-27 | (pending) |
| `apps/core/internal/models/booking_confirmed_outbox.go` (implementation) | (pending) | (pending) |
| `apps/core/migrations/NNNNNN_booking_confirmed_outbox.up.sql` / `.down.sql` (implementation) | (pending) | (pending) |
| `apps/core/internal/booking/service.go` (implementation) | (pending) | (pending) |
| `docs/architecture/schema-erd.md` (implementation) | (pending) | (pending) |

## Risks / open questions

- **H5 is a hard block.** The migration cannot be authored until TKT-207ae names the executable carrier; writing it against a nonexistent `migrate diff` would reproduce the drift.
- **UNIQUE must reach existing schemas.** A renderer that only affects new schemas would leave duplicate `booking_id` rows in already-materialized tenants (ADR-052 Deferred 5); the fail-closed refusal therefore sits at the workflow's `CreateSession`, not at this emit.
- **ABA is `verify`.** `bookings` has no version/`updated_at`; a generation column is Deferred 7 and owned by the reconciliation slice, not here.
- **ADR-052 is on user HOLD.** Status stays `draft`; acceptance does not authorize dispatch by itself — dispatch remains the user's explicit ruling.
- **By addition (2026-11-27) — H5 hard-block risk DISCHARGED; the original H5 bullet above stays byte-identical.** TKT-207ae closed at `10c68513` (`docs(tickets): close TKT-207ae migration-policy carrier truth`); the executable carrier is named, so the "migration cannot be authored" risk is historical, not open.
- **By addition (2026-11-27) — ADR-052 HOLD risk DISCHARGED; the original HOLD bullet above stays byte-identical.** Verbatim user ruling 2026-11-27: "ok accept ADR then begin 207ae/aa/ab/z in sequence". The architect recorded it at ADR commits `03b62a9a` (ADR status + decision row) and `70d7e7bb` (session record). Acceptance clears that gate only: Status stays `draft`, ACs stay unticked, and dispatch remains the user's explicit ruling.
