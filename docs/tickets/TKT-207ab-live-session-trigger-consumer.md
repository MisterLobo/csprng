<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Live-session trigger relay/consumer — tenant context, durable job, one `session_id`, workflow start

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, booking
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); security (security review, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Depends on:** TKT-207 (parent), TKT-207aa (outbox carrier must exist), TKT-207ae (H5 carrier for job SQL), ADR-052 (acceptance + H2)
- **Depended on by:** TKT-207z (cannot close until the real workflow start caller lands)
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Governing ADR:** [ADR-052](../adr/ADR-052-live-session-ownership.md) D2 steps 2–3, D4, D7, D9 — **`accepted` 2026-11-27** (user ruling); gates discharged

## Goal

A sibling JetStream relay + durable NATS consumer in `apps/core/internal/server/live_session_trigger.go` drains the [TKT-207aa](TKT-207aa-tenant-session-outbox-carrier.md) outbox, opens an F3-verified tenant context, creates a durable async job keyed `(tenant_id, booking_id)`, mints and records the opaque `session_id` **once**, and starts `LiveSessionWorkflow` with ID `{tenant_id}:session:lifecycle:{session_id}` treating Temporal `AlreadyStarted` as success. Production refuses to boot without NATS/JetStream or with a superuser/BYPASSRLS role; logs carry no full identifiers or secrets. The consumer never writes `tenant.sessions` — ADR-051 D1 is preserved.

## Requirements

- **R1 — Uniform sibling wiring.** The relay/consumer is registered from `RunWithDeps` beside HTTP/gRPC, reuses the open DB handle and loaded config, and closes from the same deferred teardown; the start log is in the `server:` family with consumer/stream fields. Supersedes: none.
- **R2 — Tenant context before any write.** Open from the outbox row's server-derived `RoutingTenant`: F3 cross-check denies on `schema_name` / `ChannelSchemaName` mismatch, `SET LOCAL search_path` is the **first** statement, `app.current_tenant` is set, `current_schema()` is verified, and an absent/failed context produces no write anywhere and no `public` fallback. Supersedes: none.
- **R3 — Durable job, one id, idempotent start.** Unique `(tenant_id, booking_id)` job; `session_id` minted once with a v4 UUID, recorded on the job **before** `ExecuteWorkflow`; repeat delivery reuses the recorded id; workflow ID is `{tenant_id}:session:lifecycle:{session_id}`; `AlreadyStarted` is success. Supersedes: none.
- **R4 — Production fail-closed and PII-free logs.** In production, refuse boot when NATS/JetStream is absent or the role is superuser/BYPASSRLS; non-production warn-and-skip stays a disclosed residual (rows delayed, not lost). Log metadata is tenant-scoped with no full ids, secrets or PII. Supersedes: none.
- **R5 — Workflow remains the only session writer.** The consumer writes the job and starts the workflow only; it never inserts/updates `tenant.sessions` and adds no signal type or mint predicate. Supersedes: none.

## Background / context

ADR-052 D2 steps 2–3 pin the middle hops: the relay publishes the committed outbox row; a durable NATS consumer opens tenant context and creates a durable job keyed `(tenant_id, booking_id)`; the job creator mints the opaque `session_id` once, records it, and starts `LiveSessionWorkflow` with ADR-051 D4's ID scheme, treating `AlreadyStarted` as success. D4 names the F3 cross-check and the `search_path`-first rule and records registry-wide reach as a disclosed residual. D7 keeps media Temporal-free — if this lane is down, start/join still work and only lifecycle hardening is absent. D9 owes a production boot assertion because the inherited `provider_activated` relay warns and skips in **every** venue.

Landed seams, resolved by symbol (ADR-052's line pins were partly stale; symbols are authoritative):

- `apps/core/internal/server/provider_activated.go` → `startProviderActivated` — the sibling to mirror: relay + consumer goroutines, `server: provider.activated relay+consumer starting` log with consumer/stream fields, tenant handle opener from `cfg.DatabaseURL`, warn-and-skip on nil DB / empty `NATS_URL` / unreachable NATS / no JetStream, and a returned stop func.
- `apps/core/internal/server/server.go` → the `RunWithDeps` call site of `startProviderActivated` and its deferred `providerActivatedStop()` teardown — the exact registration shape to copy.
- `apps/core/internal/server/availability_wiring.go` → `isProductionEnvironment` — the existing production discriminator (ADR-052 round-2 re-pin), reused rather than inventing a new one.
- `apps/core/internal/authz/tenant_channel.go` → `ResolveTenantChannelByID` — denies on disagreement between stored `schema_name` and `ChannelSchemaName(row.Slug)`.
- `apps/core/internal/db/doc.go` → the `SET LOCAL search_path`-first rule; `apps/core/internal/db/rls.go` → `ProtectedTables()` — RLS covers only three global public tables, so tenant schemas rely on the explicit context, not RLS.
- `infrastructure/kustomize/infra/percona/role-init.sql` → the `csprng_app` NOSUPERUSER/NOBYPASSRLS role, versus the default DSN's superuser role in `apps/core/internal/config/config.go` → config load — hence the boot assertion.
- `apps/core/internal/booking/booking_grpc.go` → the existing `ExecuteWorkflow` caller, which turns any start error into `codes.Internal`; this ticket introduces the `AlreadyStarted`-as-success carve-out at the new call site only.

The job carrier is a Go-first tenant model in this ticket's scope (model → `TenantModels()` → rendered SQL → parity gate → ERD, same commit), created after H5 names the carrier; it is distinct from the outbox of TKT-207aa and from the `sessions` unique pin owned by TKT-207z/H2.

## Scope

- In scope:
  - The new `live_session_trigger.go` sibling, its `RunWithDeps` registration and teardown, and the `server:` family start log.
  - The JetStream relay over the TKT-207aa outbox and the durable consumer with a stable consumer name.
  - Tenant-context opening, F3 cross-check, `search_path` first, `current_schema()` verification, and no-write on failure.
  - The durable async job carrier (Go-first model + SQL + parity + ERD) keyed `(tenant_id, booking_id)`, the one-time `session_id` mint and record, and the `ExecuteWorkflow` start with the deterministic ID and `AlreadyStarted`-as-success.
  - Production boot assertions (NATS/JetStream presence, non-superuser role) and the PII-free log rule.
  - Hermetic tests for tenant context, idempotent start, production boot, and the no-session-write boundary.
- Out of scope / non-goals:
  - Writing `tenant.sessions`, the workflow's `CreateSession`, timers, signals, no-show/settle — [TKT-207z](TKT-207z-live-session-workflow.md), re-pointed by H2.
  - The outbox table itself and the `HELD → CONFIRMED` emit — [TKT-207aa](TKT-207aa-tenant-session-outbox-carrier.md).
  - Cancellation/reschedule reconciliation behavior — [TKT-207ac](TKT-207ac-booking-session-reconciliation.md).
  - Participant binding, mint enforcement, any ADR-022b amendment, and server-issued room ids — ADR-052 D5/D8 are STANDING-only with no amendment owed.
  - Join-only UI / near-slot gate — [TKT-207ad](TKT-207ad-join-only-near-slot-ui.md) (UX only, never admission).
  - Changing `migration-policy.md` or `cmd/migrate` — [TKT-207ae](TKT-207ae-migration-policy-carrier-truth.md) (H5).
  - Hardening infra (TLS/mTLS, rate limits, KMS, retention) — infrastructure, not this code slice.

### Boundary table

| Interface consumed | This ticket's half | Owning ticket's half |
| ------------------ | ------------------ | -------------------- |
| TKT-207aa outbox row (`RoutingTenant`, opaque `booking_id`, `event_type`) | Read committed rows; mark processed only after PubAck | Emit/upsert the row and own `UNIQUE (booking_id)` and event vocabulary |
| `provider_activated.go` relay/consumer shape | Copy the sibling file, registration, teardown and `server:` log family; add this lane's own consumer name | The provider lane stays byte-identical; no shared refactor |
| F3 tenant context (`ResolveTenantChannelByID`, `db/doc.go`) | Open, cross-check and verify `search_path`/`current_schema()` per message; refuse on mismatch | The authz/db seams are unchanged |
| `LiveSessionWorkflow` start (`booking_grpc.go` caller pattern) | Call `ExecuteWorkflow` with the deterministic ID and idempotent-start handling | Workflow body, `CreateSession`, timers and signals stay in TKT-207z |

## Implementation details

- **File and registration** — new `apps/core/internal/server/live_session_trigger.go` with a `startLiveSessionTrigger(ctx, cfg, dbHandle, …) func()` returning a stop func; call it in `RunWithDeps` beside the `startProviderActivated` call and invoke the returned `liveSessionTriggerStop()` in the same deferred teardown block. Start log: `log.Info("server: live.session relay+consumer starting", zap.String("consumer", <consumer>), zap.String("stream", <stream>))`.
- **Carrier** — new Go-first job model, e.g. `LiveSessionTriggerJob`, `bun.BaseModel` registered in `TenantModels()`, unique `(tenant_id, booking_id)`, with `session_id uuid.UUID NOT NULL`, `workflow_id text NOT NULL`, `created_at`, `processed_at`. Rendered up/down SQL + parity + ERD in the same commit.
- **Tenant context sequence (fixed order)** — (1) read row's server-derived `RoutingTenant`; (2) `ResolveTenantChannelByID` and deny on `schema_name` vs `ChannelSchemaName` mismatch; (3) `SET LOCAL search_path` as the **first** statement in the tenant transaction; (4) set `app.current_tenant`; (5) verify `current_schema()`; only then write the job. No `public` fallback; any failure returns without a write.
- **Identity** — `session_id = uuid.New()` (v4), minted once and stored on the job before `ExecuteWorkflow`; a redelivery reads the recorded id instead of minting again. `workflow_id = fmt.Sprintf("%s:session:lifecycle:%s", tenantID, sessionID)` per ADR-051 D4. No UUIDv5-from-booking-id, no namespace decision.
- **Start semantics** — call `ExecuteWorkflow` on the workflow-type task queue; a Temporal `AlreadyStarted`/already-running error is returned as success; other start errors fail the delivery and feed the consumer's retry/dead-letter path (never swallowed into a false success). The landing booking caller's blanket `codes.Internal` conversion is the precedent being narrowed **at this call site only**.
- **Boot posture** — hermetic dev/test mode uses fake NATS/store seams (`go test ./...` with no DSN, no NATS, no Temporal). Production mode dials `cfg.NATSURL`, opens tenant handles from `cfg.DatabaseURL`, and uses `isProductionEnvironment` to refuse boot on nil DB / missing NATS / unavailable JetStream / superuser or BYPASSRLS role. Non-prod keeps the inherited warn-and-skip with a logged residual (rows delayed, not lost). This seam is an interface/config boundary, never an `if env == "dev"` sprinkled in the logic.
- **Log hygiene** — tenant-scoped metadata only: consumer/stream names, tenant id, booking id prefix, job id. Never full booking/session ids, bearer tokens, secrets or PII; ADR-052 D9's owed bar.
- **Boundary** — consumed-interface splits are in the Scope boundary table; no contract decision is left to the implementer.

## Prerequisites

- **ADR-052 acceptance** (user-only; `reviewed`, on HOLD) and **H2** (TKT-207z AC re-pointing + two-lane pre-flight at one HEAD).
- **By addition (2026-11-27) — ADR-052 HOLD discharged; the original bullet above stays as landed history.** The user ruled 2026-11-27 that ADR-052 is `accepted` (verbatim: "ok accept ADR then begin 207ae/aa/ab/z in sequence"); the architect recorded it at commits `03b62a9a` (ADR status + decision row) and `70d7e7bb` (session record), and this ticket's header now reads `accepted`. This discharges the ADR-acceptance gate only; **H2** remains a separate gate and dispatch remains the user's explicit ruling. This bullet supplements the original by addition — the original `reviewed`/HOLD text is not rewritten or removed, because it is landed cut-time history.
- **TKT-207aa `done`** — the outbox carrier and confirm emit must exist; this consumer has nothing to drain otherwise.
- **H5 / TKT-207ae** must name the migration carrier before this ticket authors its job-carrier SQL.
- **No live venue for the bars.** All five ACs are hermetic (`go test` with fake seams) or scoped git probes. If a lane needs manual prod-mode iteration, use the sanctioned scratch venue `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (never 5432) and a scratch NATS; STOP LINE: if either is unreachable, record the exact missing URL/port, run the hermetic bars only, and do not point at the durable cluster.

## Plan

1. Land the Go-first job model + SQL + parity + ERD, then the sibling `live_session_trigger.go` and its `RunWithDeps` registration/teardown.
2. Add hermetic tests for tenant context (deny-on-mismatch, search_path order), idempotent one-id start, production boot refusal, and no-session-write; run the parity gate.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`; security reviews the tenant-context and log-hygiene bars.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut under TKT-207 as `207ab`, `draft`, after `207aa` | The trigger chain is the ADR-052 family's second hop; depends on the outbox. Double-letter suffixes are accepted by `gate-ticket-uniqueness.mjs` and already used by `TKT-316aa`. | Standalone 407 family — rejected by user ruling; starting before 207aa — rejected: no carrier to drain. |
| 2026-11-27 | New server sibling file + `RunWithDeps` registration, not a new binary | House directive 2026-11-17: uniform JetStream consumer lanes mirror `provider_activated.go`, register beside HTTP/gRPC, reuse DB/config and teardown, log in the `server:` family so one grep finds every registration. | One-off wiring at the top of `main()` — rejected: breaks uniformity and hides the lane from the grep. |
| 2026-11-27 | Tenant context is F3 cross-check + `search_path` first + `current_schema()` verify; no `public` fallback | ADR-052 D4; RLS covers only three global public tables, so search_path-only isolation needs the cross-check and least-privilege role. Registry-wide reach stays a disclosed residual. | Trusting the outbox row's tenant string alone — rejected: tenant confusion; RLS-only isolation — rejected: inert for tenant schemas and superuser. |
| 2026-11-27 | Job mints a v4 UUID once and records it before `ExecuteWorkflow`; `AlreadyStarted` is success | ADR-052 D2/D3: the workflow ID embeds `session_id`, so it must exist before start; recording it on the durable job makes replay safe. | UUIDv5 from `booking_id` — rejected: rewrites the PK convention and needs a namespace decision; minting per delivery — rejected: replays fork the ID. |
| 2026-11-27 | Production refuses NATS/JetStream absence and a superuser/BYPASSRLS role; non-prod warn-and-skip disclosed | ADR-052 D9: the inherited relay warns and skips in every venue, which has no production discriminator; the default DSN is superuser. | Claiming the landed relay is already fail-closed — rejected: false at HEAD; opening tenant handles as superuser — rejected: RLS inert. |
| 2026-11-27 | No session write, no binding/mint change | ADR-051 D1 is preserved (workflow is writer) and ADR-052 D5 is STANDING-only with no amendment owed. | Consumer-as-writer (rounds 1–2 reading) — withdrawn; participant-binding ticket — rejected: no amendment owed, Deferred 2 owns it. |
| 2026-11-27 | By addition: ADR-052 is `accepted` (user ruling 2026-11-27); this ticket's header was stale at `reviewed`/HOLD at cut | The user accepted ADR-052 with the verbatim message "ok accept ADR then begin 207ae/aa/ab/z in sequence"; the architect recorded it at commits `03b62a9a` (ADR status + decision row) and `70d7e7bb` (session record). TKT-207ae recorded the same discharge first at `ddcc8c66`; this row follows that precedent for the remaining family children. A reviewer reading the stale `reviewed`/HOLD gate state would return a STALE pre-flight finding and block promotion, so the header clause and a by-addition Prerequisites note are corrected now while the original cut-time text and all prior rows stay byte-identical. Status stays `draft`; no AC is ticked and this cutter lane runs no pre-flight, promotion or dispatch. | Rewrite the stale header/bullet in place — rejected: append-only discipline, and a rewrite destroys the landed cut-time text the pre-flight lanes grade; ignore the stale line — rejected: a reviewer would read a false gate state, the 207ae pass-1 STALE blocker; promote before pre-flight — rejected: promotion needs both read-only lanes ACCEPT at one HEAD, and dispatch remains the user's explicit ruling. |

## Acceptance criteria

- [ ] **AC1 — Lane is registered and torn down beside the provider lane (R1).** Pass bar: `cd apps/core && grep -Fq 'startLiveSessionTrigger(ctx' internal/server/server.go && grep -Fq 'liveSessionTriggerStop()' internal/server/server.go && grep -Fq 'server: live.session relay+consumer starting' internal/server/live_session_trigger.go && echo OK` → exit 0, output `OK` (guarded positive greps on named files: a missing file or absent wiring fails closed).
- [ ] **AC2 — Tenant context is F3-verified and `search_path`-first with no fallback (R2).** Pass bar: `cd apps/core && go test ./internal/server -run '^TestLiveSessionTriggerTenantContext$' -count=1 -v` → exit 0, `--- PASS: TestLiveSessionTriggerTenantContext` in output (hermetic: mismatch denied, `SET LOCAL search_path` first, `current_schema()` verified, no-write on absent context).
- [ ] **AC3 — One `session_id`, recorded before start, with idempotent workflow start (R3).** Pass bar: `cd apps/core && go test ./internal/server -run '^TestLiveSessionTriggerIdempotentStart$' -count=1 -v` → exit 0, `--- PASS: TestLiveSessionTriggerIdempotentStart` in output (hermetic: redelivery reuses the recorded id, workflow ID matches `{tenant}:session:lifecycle:{session_id}`, `AlreadyStarted` is success, other errors retry).
- [ ] **AC4 — Production boot fails closed and logs carry no full identifiers (R4).** Pass bar: `cd apps/core && go test ./internal/server -run '^TestLiveSessionTriggerProductionBootFailClosed$' -count=1 -v` → exit 0, `--- PASS: TestLiveSessionTriggerProductionBootFailClosed` in output (production refuses missing NATS/JetStream and the superuser role; captured log output has no full booking/session ids or secrets).
- [ ] **AC5 — Consumer never writes a session row (R5).** Pass bar: `cd apps/core && test -s internal/server/live_session_trigger.go && ! rg -q 'CreateSession\(|INSERT INTO[[:space:]]+sessions|UPDATE[[:space:]]+sessions' internal/server/live_session_trigger.go && echo OK` → exit 0, output `OK` (`test -s` guards the negative grep against a vacuous green on a missing/empty file).

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |

## Verification

Cut-time baseline probes (repo root, 2026-11-27):

```
grep -n 'func startProviderActivated' apps/core/internal/server/provider_activated.go → hit (sibling)
grep -n 'startProviderActivated(ctx' apps/core/internal/server/server.go → hit (registration)
grep -n 'isProductionEnvironment' apps/core/internal/server/availability_wiring.go → hit (discriminator)
grep -n 'func ResolveTenantChannelByID' apps/core/internal/authz/tenant_channel.go → hit (F3 seam)
ls apps/core/internal/server/live_session_trigger.go → exit 1 (new file, not yet cut)
```

Implementation runs the five AC bars above and pastes their outputs here; QA rows are filed under `## Audit`.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-27 | project-manager | Cut: ticket authored, Status draft, P3 | AC1–AC5 written with command pass bars; 6 decision rows seeded; depends on 207aa + H5 |

## Files touched (TKT-207ab)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-207ab-live-session-trigger-consumer.md` | 2026-11-27 | (pending) |
| `docs/tickets/README.md` (index row) | 2026-11-27 | (pending) |
| `apps/core/internal/server/live_session_trigger.go` (implementation) | (pending) | (pending) |
| `apps/core/internal/server/server.go` (implementation) | (pending) | (pending) |
| `apps/core/internal/models/live_session_trigger_job.go` (implementation) | (pending) | (pending) |
| `apps/core/migrations/NNNNNN_live_session_trigger_job.up.sql` / `.down.sql` (implementation) | (pending) | (pending) |
| `docs/architecture/schema-erd.md` (implementation) | (pending) | (pending) |

## Risks / open questions

- **Media independence (ADR-052 D7).** If this lane is down, start/join must still work; no join path may read a session row or workflow state. A regression here is a P0-class availability defect.
- **Inherited relay residual (D9/Deferred 9).** The provider relay's warn-and-skip has no production discriminator; this ticket adds a production assertion for the **new** lane only and does not retrofit the provider lane.
- **Job-carrier migration is H5-gated.** No SQL until TKT-207ae names the executable carrier.
- **Idempotency is load-bearing.** Minting twice or treating `AlreadyStarted` as an error forks the workflow ID or blocks redelivery; AC3 is the gate.
- **ADR-052 is on user HOLD** — dispatch remains the user's explicit ruling after acceptance and H2.
