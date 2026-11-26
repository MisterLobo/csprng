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

## Implementation details

- **Struct** — `apps/core/internal/models/booking_confirmed_outbox.go`, type `BookingConfirmedOutbox`, `bun:"table:booking_confirmed_outbox"`. Fields mirror the two precedent outboxes: `ID uuid.UUID` (`pk`, `gen_random_uuid()`), `BookingID uuid.UUID` (`booking_id,notnull,unique,type:uuid`), `RoutingTenant string` (`tenant_id,notnull,type:text`), `EventType string` (`event_type,notnull,type:text`), `Payload []byte` (`payload,notnull,type:jsonb`), `Attempts int32`, `Processed bool`, `ProcessedAt *time.Time`, `LastError *string`, `DeadLetter bool`, `CreatedAt time.Time`. `UniqueConstraints()` returns `[][]string{{"booking_id"}}`.
- **Event-type vocabulary (pinned, no new constant)** — `event_type` is the booking action event name: `EventBookingConfirmed` (`"BookingConfirmed"`) for the confirm/reschedule case and `EventBookingCancelled` (`"BookingCancelled"`) for cancellation; both constants already exist (`service.go` → `EventBookingConfirmed`, `saga.go` → `EventBookingCancelled`). A **reschedule re-emits `BookingConfirmed` with the updated opaque slot in the payload** — no `BookingRescheduled` constant is invented, and the workflow re-reads the authoritative booking row at timer fire (ADR-052 D3). This is the decision that lets one `UNIQUE (booking_id)` row collapse confirm → cancel/reschedule without widening ADR-051's closed signal set.
- **Payload shape** — JSON object with only opaque `booking_id` and the tenant id plus the event's slot fields as read from the authoritative booking row. No participant PII, no full identifiers, no secrets. Log lines carry tenant-scoped metadata only.
- **Upsert** — `ON CONFLICT (booking_id) DO UPDATE SET event_type = EXCLUDED.event_type, payload = EXCLUDED.payload, attempts = 0, processed = false`. `DO NOTHING … RETURNING` is rejected (zero rows on conflict; ADR-052 round-1 defect).
- **Transaction seam** — the upsert is called from the existing `HELD → CONFIRMED` handler with the transaction handle already open there; `RoutingTenant` is read from that transaction's server-side tenant identity, never from the request/header. No new public parameter is added to the transition API for tenant id.
- **Renderer seam** — extend `apps/core/internal/models/availability.go` → `TableIndex` (fields `Table`, `Name`, `Columns`) with a UNIQUE capability, and register the index through `models/tenant.go` → `tenantExtraIndexes()` / `createIndexSQL` / `ensureTenantIndexes`. The consumer must not write where the constraint is absent; the fail-closed refusal at session-create time belongs to the workflow's `CreateSession` activity (ADR-052 round-3 actor correction), not to this emit.
- **Boundary** — consumed interfaces and their split are in the Scope boundary table; no contract decision is left to the implementer.

## Prerequisites

- **ADR-052 acceptance** (user-only; ADR is `reviewed`, on HOLD). No implementation lands before acceptance.
- **By addition (2026-11-27) — ADR-052 HOLD discharged; the original bullet above stays as landed history.** The user ruled 2026-11-27 that ADR-052 is `accepted` (verbatim: "ok accept ADR then begin 207ae/aa/ab/z in sequence"); the architect recorded it at commits `03b62a9a` (ADR status + decision row) and `70d7e7bb` (session record), and this ticket's header now reads `accepted`. This discharges the ADR-acceptance gate only; **H2** remains a separate gate and dispatch remains the user's explicit ruling. This bullet supplements the original by addition — the original `reviewed`/HOLD text is not rewritten or removed, because it is landed cut-time history.
- **H2** — TKT-207z AC re-pointing plus the two-lane draft pre-flight at one HEAD must clear before this family is dispatched; this ticket's own pre-flight is not run at cut.
- **H5** — [TKT-207ae](TKT-207ae-migration-policy-carrier-truth.md) resolves the `migrate diff` drift; this ticket is **blocked by H5** for its migration artifact. Do not author the SQL until the carrier is named there.
- **No live infra is required for the bars below** — the parity test and the hermetic booking tests use fake seams, so they run with no DSN and no NATS. If a lane needs manual iteration against Postgres, use the sanctioned scratch venue at `localhost:15432` (role `csprngtest_app`, NOSUPERUSER/NOBYPASSRLS), never port 5432; STOP LINE: if unreachable, record the exact missing port and continue with the hermetic bars only — never improvise access.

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

## Acceptance criteria

- [ ] **AC1 — Tenant model/SQL parity passes with the new carrier (R1).** Pass bar: `cd apps/core && go test ./internal/provision -run '^TestTenantModelsParityWithTenantTemplate$' -count=1 -v` → exit 0, `--- PASS: TestTenantModelsParityWithTenantTemplate` in output.
- [ ] **AC2 — Emit shares the confirm transaction and writes no session row (R2).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestConfirmedOutboxSameTransaction$' -count=1 -v` → exit 0, `--- PASS: TestConfirmedOutboxSameTransaction` in output (hermetic test: rolled-back transition leaves no outbox row, committed transition leaves exactly one, and no `tenant.sessions` insert occurs).
- [ ] **AC3 — Latest event wins on one row per booking (R3).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestConfirmedOutboxUpsertLatest$' -count=1 -v` → exit 0, `--- PASS: TestConfirmedOutboxUpsertLatest` in output (confirm → cancel → reschedule leaves one row with the last `event_type`/`payload` and `attempts = 0`, `processed = false`).
- [ ] **AC4 — Provenance is server-derived and a caller tenant is refused (R4).** Pass bar: `cd apps/core && go test ./internal/booking -run '^TestConfirmedOutboxRoutingTenantProvenance$' -count=1 -v` → exit 0, `--- PASS: TestConfirmedOutboxRoutingTenantProvenance` in output (positive: `RoutingTenant` equals the transaction's server identity; negative: a caller-supplied tenant is refused and no row lands).
- [ ] **AC5 — ERD refreshed in a `Refs: TKT-207aa` landing commit (R5).** Pass bar: `test -n "$(git log --format='%H' --grep='Refs: TKT-207aa')" && git log --format='%H' --grep='Refs: TKT-207aa' | xargs -I{} git diff --name-only {}^! -- docs/architecture/schema-erd.md | grep -Fq 'schema-erd.md' && echo OK` → exit 0, output `OK`.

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
