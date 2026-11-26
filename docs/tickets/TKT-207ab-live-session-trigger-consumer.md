<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Live-session trigger relay/consumer — tenant context, durable job, one `session_id`, workflow start

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, booking
- **Status:** open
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

- **By addition (2026-11-27) — STALE path correction (both pre-flight lanes); this SUPERSEDES the `apps/core/internal/booking/booking_grpc.go` pin in the bullet above, which stays byte-identical as landed cut-time history.** At HEAD `ff495a04bc29648169befe73f2fef2308572d8c8`, `ls apps/core/internal/booking/booking_grpc.go` returns `No such file or directory`; the real caller is `apps/core/internal/server/booking_grpc.go`: the `workflowClient.ExecuteWorkflow` call at line 220 and the blanket `status.Errorf(codes.Internal, "workflow start: %s", err)` at line 225 (verified with `grep -n 'ExecuteWorkflow' apps/core/internal/server/booking_grpc.go` and `grep -n 'codes.Internal' apps/core/internal/server/booking_grpc.go`; the client interface is at line 35). The `AlreadyStarted`-as-success carve-out is introduced at this ticket's NEW call site only; the landing caller stays byte-identical. Symbols are authoritative; the old path is not executable as written.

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
- **By addition (2026-11-27) — role-check seam pin (EXPRESS, both lanes).** Production boot refusal is measured through `db.CheckRLSVenue` (`apps/core/internal/db/rls.go:320`; `CheckRLSVenueFor` at line 328), whose `RLSVenue` carries the measured `Superuser` and `BypassRLS` fields (`rls.go:234-238`) among six disqualifiers. Refuse boot on EITHER field, not superuser alone, and surface the reason in the log without full identifiers. `rls.go:192` records NO PRODUCTION CALLER TODAY, so this lane wires the first production caller for the NEW lane only and does not retrofit the provider lane. R4's boot bar therefore asserts both role attributes.
- **By addition (2026-11-27) — fake-NATS/store injection seam pin (EXPRESS, technical lane).** The seam is `relay.NATSClient` (`apps/core/internal/audit/relay/nats.go` — the pre-flight pin at line 17 lands on the `PublishMsg` comment; the interface declaration is at line 13, with methods at lines 15–22), produced in production by `relay.NewNATSClient(cfg.NATSURL)`. Mirror the provider lane's split: `startProviderActivated` builds the client at `provider_activated.go:102`, while `apps/core/internal/providersync/nats.go:115,160,312` defines the `NATSClient`, `OutboxStore` and `RunRelay` seams with `fakeNATSClient` in `nats_test.go:22`. `startLiveSessionTrigger` accepts an injected `relay.NATSClient` and a job/outbox store seam (parameters or a deps struct), so hermetic tests inject fakes while `RunWithDeps` passes the real client and the already-open DB handle. This is an interface/config boundary, never an `if env == "dev"` branch.
- **By addition (2026-11-27) — `AlreadyStarted` classification pin (EXPRESS, technical lane; exact runtime surface tagged `verify`).** Use a concrete classifier that accepts `*serviceerror.WorkflowExecutionAlreadyStarted` (`go.temporal.io/api v1.63.6`, `serviceerror/workflow_execution_already_started.go`) OR a raw `status.Code(err) == codes.AlreadyExists`, mirroring the landed `isNamespaceAlreadyExists` at `apps/core/internal/provision/provisioner.go:382-388`. Do not invent a new error type and do not convert other start errors into false success. `verify`: the SDK returns `WorkflowExecutionAlreadyStarted` when `WorkflowExecutionErrorWhenAlreadyStarted` is set (`go.temporal.io/sdk v1.49.0`, `internal/client.go:95`), so the implementer must confirm which surface the new call site observes and record that evidence at QA. The landing caller's blanket `codes.Internal` (`server/booking_grpc.go:225`) is narrowed at this call site only.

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
| 2026-11-27 | By addition — correction to the earlier "reject in-place rewrite" prose: metadata freshness header updates ARE correct; append-only binds decision, AC and narrative text | Both pre-flight HOLDs read that phrase as forbidding every in-place edit. What was rejected is rewriting landed NARRATIVE — decision rows, AC text, Prerequisites/Risks bullets. Live gate metadata such as the `- **Governing ADR:**` header clause is freshness state, not history: leaving a discharged `reviewed`/HOLD there shows each reader a false gate state. This fix set changed no header byte (the header already read `accepted`) and appended every other fix, so the distinction is now explicit rather than inferred. | Delete or reword an existing row — rejected: append-only; restore a stale gate clause — rejected: false gate state; treat a metadata refresh as a history rewrite — rejected: different byte classes. |
| 2026-11-27 | By addition — PASS-1 FIX SET landed for both draft pre-flight HOLDs (technical `database-lead` C+ and lifecycle `backend-qa` C+); PM cutter scope only | The technical lane returned STALE (nonexistent `booking/booking_grpc.go` pin), VACUOUS GREEN (AC2/AC3/AC4 bare `go test -run` bars), REACH (job-carrier chain in Goal/Scope/Impl/Plan with no bar), EXPRESS (missing role-check, fake-NATS/store and `AlreadyStarted` seam pins) and a targeted-parity ask; the lifecycle lane returned the same STALE and VACUOUS GREEN plus COMPOUND AC1/AC4 and the discharged ADR HOLD. Every closure is an appended correction, bullet, decision row or AC, and every original line, box and decision row stays byte-identical. AC6-AC15 were measured RED at HEAD `ff495a04bc29648169befe73f2fef2308572d8c8` for deliverable absence only, with needle discrimination on scratch fixtures outside the repo. Status stays `draft`, every AC box stays unticked, and this lane runs no pre-flight, promotion, dispatch, close or push. | Rewrite in place — rejected: append-only discipline and it destroys the landed text the lanes grade; ignore the HOLDs — rejected: a draft with vacuous bars is never dispatched; promote before re-review — rejected: promotion needs both lanes ACCEPT at one HEAD and dispatch is the user's separate ruling. |
| 2026-11-27 | By addition — draft→open promotion on dual pre-flight ACCEPT (technical `backend-lead` grade `A−`; lifecycle `backend-qa` grade `A−`); PM cutter only, no dispatch, QA, close or push | Both read-only lanes were unprimed and judged the SAME ticket bytes at HEAD `5fa6ab679aee7fc25e22b1a5c5d665b5450443fa`. Passes: 2 (pass-1 HOLD `STALE`/`REACH`/`EXPRESS`/`MECHANIC`/`COMPOUND`; pass-2 dual ACCEPT); hard cap of 10 not reached. Pass-1 fix set, all by addition with no landed byte rewritten: AC6–AC15 guarded single-outcome bars; caller-path correction (stale `apps/core/internal/booking/booking_grpc.go` replaced by the real `apps/core/internal/server/booking_grpc.go` — `ExecuteWorkflow` at line 220 and blanket `codes.Internal` at line 225); role-check seam pin (`db.CheckRLSVenue` at `rls.go:320`, refuse on EITHER `Superuser` or `BypassRLS`); `AlreadyStarted` classification pin (`*serviceerror.WorkflowExecutionAlreadyStarted` OR `status.Code == codes.AlreadyExists`, exact runtime surface tagged `verify`); ADR-052 HOLD discharge (user ruling 2026-11-27, architect commits `03b62a9a`/`70d7e7bb`). Non-blocking residuals recorded as reported: superseded AC2/AC3/AC4 vacuous bare `go test -run` bars stay byte-identical and are ticked at close only on guarded replacements AC6/AC7/AC8 (TKT-155g); compound AC1/AC4 split by addition into AC14 (teardown) and AC8/AC15 (boot/log) with originals byte-identical; one stale AC11 parenthetical (lifecycle lane, non-blocking). Status flips draft→open on the 2026-11-14 auto-promotion rule with no separate dispatch word; AC boxes stay unticked; ADR acceptance stays user-only; dispatch remains the user's explicit ruling. | Promote on one lane — rejected: the rule requires both halves ACCEPT at one HEAD; rewrite superseded ACs or compound originals in place — rejected: append-only discipline, and it destroys the bytes the lanes graded; tick AC boxes or dispatch the build — rejected: pre-flight promotion grants neither; treat the stale AC11 parenthetical as blocking — rejected: the lifecycle lane graded it non-blocking. |

## Acceptance criteria

- [ ] **AC1 — Lane is registered and torn down beside the provider lane (R1).** Pass bar: `cd apps/core && grep -Fq 'startLiveSessionTrigger(ctx' internal/server/server.go && grep -Fq 'liveSessionTriggerStop()' internal/server/server.go && grep -Fq 'server: live.session relay+consumer starting' internal/server/live_session_trigger.go && echo OK` → exit 0, output `OK` (guarded positive greps on named files: a missing file or absent wiring fails closed).
- [ ] **AC2 — Tenant context is F3-verified and `search_path`-first with no fallback (R2).** Pass bar: `cd apps/core && go test ./internal/server -run '^TestLiveSessionTriggerTenantContext$' -count=1 -v` → exit 0, `--- PASS: TestLiveSessionTriggerTenantContext` in output (hermetic: mismatch denied, `SET LOCAL search_path` first, `current_schema()` verified, no-write on absent context).
- [ ] **AC3 — One `session_id`, recorded before start, with idempotent workflow start (R3).** Pass bar: `cd apps/core && go test ./internal/server -run '^TestLiveSessionTriggerIdempotentStart$' -count=1 -v` → exit 0, `--- PASS: TestLiveSessionTriggerIdempotentStart` in output (hermetic: redelivery reuses the recorded id, workflow ID matches `{tenant}:session:lifecycle:{session_id}`, `AlreadyStarted` is success, other errors retry).
- [ ] **AC4 — Production boot fails closed and logs carry no full identifiers (R4).** Pass bar: `cd apps/core && go test ./internal/server -run '^TestLiveSessionTriggerProductionBootFailClosed$' -count=1 -v` → exit 0, `--- PASS: TestLiveSessionTriggerProductionBootFailClosed` in output (production refuses missing NATS/JetStream and the superuser role; captured log output has no full booking/session ids or secrets).
- [ ] **AC5 — Consumer never writes a session row (R5).** Pass bar: `cd apps/core && test -s internal/server/live_session_trigger.go && ! rg -q 'CreateSession\(|INSERT INTO[[:space:]]+sessions|UPDATE[[:space:]]+sessions' internal/server/live_session_trigger.go && echo OK` → exit 0, output `OK` (`test -s` guards the negative grep against a vacuous green on a missing/empty file).

- [ ] **AC6 — Tenant context is F3-verified and `search_path`-first, guarded (R2).** Pass bar: `cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionTriggerTenantContext$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionTriggerTenantContext' && echo OK` → exit 0, final output `OK` with `--- PASS: TestLiveSessionTriggerTenantContext` in the captured test output. The `PASS`-line guard fails a `[no tests to run]` build, so this is the guarded replacement for AC2; AC2 stays byte-identical and its box is ticked at close only on this bar's green evidence (TKT-155g).
- [ ] **AC7 — One `session_id`, recorded before start with idempotent start, guarded (R3).** Pass bar: `cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionTriggerIdempotentStart$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionTriggerIdempotentStart' && echo OK` → exit 0, final output `OK` with `--- PASS: TestLiveSessionTriggerIdempotentStart` in the captured test output. Guarded replacement for AC3; AC3 stays byte-identical and is ticked at close only on this bar's green evidence (TKT-155g).
- [ ] **AC8 — Production boot fails closed, guarded (R4).** Pass bar: `cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionTriggerProductionBootFailClosed$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionTriggerProductionBootFailClosed' && echo OK` → exit 0, final output `OK` with `--- PASS: TestLiveSessionTriggerProductionBootFailClosed` in the captured test output. Guarded replacement for AC4's boot half; AC4 stays byte-identical and is ticked at close only on the guarded evidence (TKT-155g).

- **By addition (2026-11-27) — AC2/AC6, AC3/AC7 and AC4/AC8 splits.** AC2, AC3 and AC4 are byte-identical and are SUPERSEDED by AC6, AC7 and AC8 respectively at the close bar: their bare `go test -run` bars exit 0 with `[no tests to run]` when the named test is absent, so only the guarded bars carry evidence. Each original box is ticked at close only on its guarded replacement's green evidence (TKT-155g precedent); every box stays unticked in this draft.

- [x] **AC9 — Job model, `TenantModels()` registration and unique pair exist (R3).** Pass bar (single outcome `OK`): `cd apps/core && m=internal/models/live_session_trigger_job.go && t=internal/models/tenant.go && test -f "$m" && grep -Fq 'LiveSessionTriggerJob' "$m" && grep -Eq 'UniqueConstraints|unique' "$m" && grep -Fq '(*LiveSessionTriggerJob)(nil)' "$t" && echo OK` → exit 0, output `OK`. The model file, symbol, unique constraint and registration needle are all absent at HEAD; `TenantModels()` (`tenant.go:381`) is the registration carrier, sibling shape `(*BookingConfirmedOutbox)(nil)`.
- [x] **AC10 — Rendered up/down SQL carries the pair's UNIQUE and the DROP (R3).** Pass bar (single outcome `OK`): `cd apps/core && u=$(ls migrations/*_live_session_trigger_job.up.sql 2>/dev/null | head -1) && d=$(ls migrations/*_live_session_trigger_job.down.sql 2>/dev/null | head -1) && test -n "$u" && test -n "$d" && grep -Eqi 'UNIQUE[[:space:]]*\([[:space:]]*tenant_id[[:space:]]*,[[:space:]]*booking_id[[:space:]]*\)' "$u" && grep -Eqi 'DROP[[:space:]]+(TABLE|INDEX)' "$d" && echo OK` → exit 0, output `OK`. Both migration paths and both needles are absent at HEAD; the Go-first chain (model → registration → rendered SQL → parity → ERD) lands in one `Refs: TKT-207ab` commit.
- [x] **AC11 — `schema-erd.md` refreshed in a `Refs: TKT-207ab` landing commit (R1).** Pass bar: `test -n "$(git log --format='%H' --grep='Refs: TKT-207ab')" && git log --format='%H' --grep='Refs: TKT-207ab' | xargs -I{} git diff --name-only {}^! -- docs/architecture/schema-erd.md | grep -Fq 'schema-erd.md' && echo OK` → exit 0, output `OK`. At HEAD the `Refs: TKT-207ab` log set is empty, so the first guard fails. This mirrors 207aa AC5 and discharges the migration-policy same-commit ERD obligation for this carrier.
- [x] **AC12 — Targeted model↔SQL parity of the job carrier's unique pair (R1, R3).** Pass bar (single outcome `OK`): `cd apps/core && m=internal/models/live_session_trigger_job.go && u=$(ls migrations/*_live_session_trigger_job.up.sql 2>/dev/null | head -1) && test -f "$m" && test -n "$u" && awk '/func \(LiveSessionTriggerJob\) UniqueConstraints\(\)/,/^}/' "$m" | grep -Fq '"booking_id"' && awk '/func \(LiveSessionTriggerJob\) UniqueConstraints\(\)/,/^}/' "$m" | grep -Fq '"tenant_id"' && grep -Eqi 'UNIQUE[[:space:]]*\([[:space:]]*tenant_id[[:space:]]*,[[:space:]]*booking_id[[:space:]]*\)' "$u" && echo OK` → exit 0, output `OK`. This is the targeted carrier bar (207aa AC6 shape) in place of the unmeetable full `TestTenantModelsParityWithTenantTemplate` gate, which is RED at HEAD for five PRE-EXISTING TKT-316o-owned findings disclosed at `TKT-316o:168`; this lane neither repairs nor re-litigates them.
- [ ] **AC13 — Production boot refuses a BYPASSRLS role, guarded (R4).** Pass bar: `cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionTriggerRejectsBypassRLS$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionTriggerRejectsBypassRLS' && echo OK` → exit 0, final output `OK` with the PASS line in the captured test output. Seam: `db.CheckRLSVenue` (`internal/db/rls.go:320`), asserting `RLSVenue.BypassRLS` in addition to superuser; the named test is genuinely absent at HEAD.

- **By addition (2026-11-27) — AC9/AC10/AC11/AC12 carrier split.** AC9 pins the Go model + registration, AC10 the rendered up/down SQL, AC11 the ERD-refresh commit and AC12 the targeted model↔SQL parity of the unique pair; each is a single-outcome `OK` bar pinned to paths this implementer creates, and each was RED at HEAD for deliverable absence only.

- [ ] **AC14 — Deferred teardown closes the consumer, guarded (R1).** Pass bar: `cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionTriggerTeardownClosesConsumer$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionTriggerTeardownClosesConsumer' && echo OK` → exit 0, final output `OK` with the PASS line in the captured test output. This is the teardown-outcome assertion split out of AC1's compound "registered and torn down".
- [ ] **AC15 — Logs carry no full identifiers or secrets, guarded (R4).** Pass bar: `cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionTriggerLogsNoFullIdentifiers$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionTriggerLogsNoFullIdentifiers' && echo OK` → exit 0, final output `OK` with the PASS line in the captured test output. This is the log-hygiene assertion split out of AC4's compound "boot fails closed and logs carry no full identifiers".

- **By addition (2026-11-27) — AC1/AC14 split (COMPOUND).** AC1's "registered and torn down" is two outcomes; AC1 stays byte-identical and AC14 carries the teardown-outcome assertion with its own named test. AC1 and AC14 TOGETHER carry the split; each box is ticked at close only on guarded evidence (TKT-155g).
- **By addition (2026-11-27) — AC4/AC15/AC8 split (COMPOUND).** AC4's "boot fails closed and logs carry no full identifiers" is two outcomes; AC4 stays byte-identical. AC8 (BYPASSRLS refusal), AC15 (no full identifiers in logs) and AC4 TOGETHER carry the split, each with its own named test/guard; boxes are ticked at close only on guarded evidence (TKT-155g).

- [x] **AC16 — Composite UNIQUE reaches EXISTING tenant schemas through the runtime renderer (R1, R3).** Pass bar (single outcome `OK`): `cd apps/core && a=internal/models/availability.go && t=internal/models/tenant.go && grep -Fq 'LiveSessionTriggerJobIndexes' "$a" && grep -Eq 'Unique:[[:space:]]*true' "$a" && grep -Fq 'LiveSessionTriggerJobIndexes' "$t" && grep -Fq 'indisunique' "$t" && echo OK` → exit 0, output `OK`. All four needles were absent at HEAD `6cadc25dcb4738fbfff3a67940090bf8f9957d9b` and are made true by this follow-up: the `TableIndex` descriptor with `Unique: true` in `availability.go`, its registration through `tenantExtraIndexes()`, and the inherited fail-closed `pg_index.indisunique` probe in `ensureTenantIndexes`. Migration 000066's named constraint `live_session_trigger_job_tenant_id_booking_id_key` already matches the runtime-rendered index name, so no migration edit was needed; new schemas see no duplicate object and existing schemas gain the invariant.

- **By addition (2026-11-27) — AC16 closes the runtime-renderer gap** disclosed in the Verification row: Bun v1.2.18's `CreateTable` cannot render a composite UNIQUE from `UniqueConstraints()`, so 000066 alone would leave already-materialized tenant schemas without the replay carrier. The fix mirrors TKT-207aa's `BookingConfirmedOutboxIndexes` posture verbatim — `tenantExtraIndexes()` → `createIndexSQL` (`CREATE UNIQUE INDEX IF NOT EXISTS`) → `ensureTenantIndexes` (`pg_index.indisunique` probe that refuses provisioning when a same-named plain index stands in). AC9–AC12 stay byte-identical and green; no prior row or AC was rewritten.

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

**By addition (2026-11-27) — PASS-1 RED-at-HEAD measurements of the ten NEW bars AC6-AC15 (repo root, HEAD `ff495a04bc29648169befe73f2fef2308572d8c8`, hermetic, no DSN/NATS/Temporal). This note describes the fix set above and claims no gate result:**

```
AC6  (TestLiveSessionTriggerTenantContext)              go test ./internal/server exits 0 with
                                                        "testing: warning: no tests to run" / "ok ... [no tests to run]";
                                                        '--- PASS:' guard exit 1 → BAR RED (absent named test, no compile error).
AC7  (TestLiveSessionTriggerIdempotentStart)             same green build / "[no tests to run]"; guard exit 1 → BAR RED.
AC8  (TestLiveSessionTriggerProductionBootFailClosed)    same shape; guard exit 1 → BAR RED.
AC9  (job model + registration)                          exit 1 at `test -f internal/models/live_session_trigger_job.go`;
                                                        `grep -Fq '(*LiveSessionTriggerJob)(nil)' internal/models/tenant.go`
                                                        independently exit 1. Both paths are readable at HEAD.
AC10 (rendered up/down SQL)                              exit 1 at `test -n "$u"`; both globs
                                                        `migrations/*_live_session_trigger_job.up.sql` and `.down.sql`
                                                        exit 2 "No such file or directory" (migrations/ itself is readable).
AC11 (ERD refresh commit)                               exit 1 at the first guard:
                                                        `git log --format='%H' --grep='Refs: TKT-207ab' | wc -l` → 0.
AC12 (targeted model/SQL parity)                         exit 1 at `test -f internal/models/live_session_trigger_job.go`;
                                                        the up SQL glob is empty, so the pair needles have no carrier.
AC13 (TestLiveSessionTriggerRejectsBypassRLS)             go test exit 0 / "[no tests to run]"; guard exit 1 → BAR RED.
AC14 (TestLiveSessionTriggerTeardownClosesConsumer)       go test exit 0 / "[no tests to run]"; guard exit 1 → BAR RED.
AC15 (TestLiveSessionTriggerLogsNoFullIdentifiers)        go test exit 0 / "[no tests to run]"; guard exit 1 → BAR RED.
```

Needle-discrimination probes used disposable fixtures OUTSIDE the repo (a scratch directory, never committed and never cited by machine-local path): a model fixture carrying `LiveSessionTriggerJob` plus `UniqueConstraints() {{"tenant_id", "booking_id"}}`, a `tenant.go` fixture carrying `(*LiveSessionTriggerJob)(nil)`, an up SQL fixture carrying `UNIQUE (tenant_id, booking_id)` and a down SQL fixture carrying `DROP TABLE` made AC9, AC10 and AC12 print `OK` with exit 0 using the exact bar bodies; needle-absent variants exit 1. A captured `--- PASS: TestNAME` line for each of the six named tests made each `grep -Fq` guard print `OK` with exit 0. A scratch git repo with a parent commit plus a `Refs: TKT-207ab` commit touching `docs/architecture/schema-erd.md` made the AC11 body print `OK` with exit 0 (a first root-commit-only fixture was disclosed as a bad fixture and rebuilt with a parent). Every bar is RED at HEAD for deliverable absence only — none for a parse error, shell syntax error or missing toolchain — and this cutter lane ticked no box.

**By addition (2026-11-27) — implementer (`database-modeling`) executed bars, DATABASE/GO-FIRST CARRIER half only; commands verbatim from AC9–AC12, run at HEAD `bd8a08ca2a9bb16d288759624259827ca5fe617a`:**

| Bar | Command (bar body verbatim) | Output |
| --- | --- | --- |
| AC9 | `cd apps/core && m=internal/models/live_session_trigger_job.go && t=internal/models/tenant.go && test -f "$m" && grep -Fq 'LiveSessionTriggerJob' "$m" && grep -Eq 'UniqueConstraints\|unique' "$m" && grep -Fq '(*LiveSessionTriggerJob)(nil)' "$t" && echo OK` | `OK`, exit 0 |
| AC10 | `cd apps/core && u=$(ls migrations/*_live_session_trigger_job.up.sql 2>/dev/null \| head -1) && d=$(ls migrations/*_live_session_trigger_job.down.sql 2>/dev/null \| head -1) && test -n "$u" && test -n "$d" && grep -Eqi 'UNIQUE[[:space:]]*\([[:space:]]*tenant_id[[:space:]]*,[[:space:]]*booking_id[[:space:]]*\)' "$u" && grep -Eqi 'DROP[[:space:]]+(TABLE\|INDEX)' "$d" && echo OK` | `OK`, exit 0 |
| AC11 | `test -n "$(git log --format='%H' --grep='Refs: TKT-207ab')" && git log --format='%H' --grep='Refs: TKT-207ab' \| xargs -I{} git diff --name-only {}^! -- docs/architecture/schema-erd.md \| grep -Fq 'schema-erd.md' && echo OK` | `OK`, exit 0; landing commit `bd8a08ca2a9bb16d288759624259827ca5fe617a` touches `docs/architecture/schema-erd.md` |
| AC12 | `cd apps/core && m=internal/models/live_session_trigger_job.go && u=$(ls migrations/*_live_session_trigger_job.up.sql 2>/dev/null \| head -1) && test -f "$m" && test -n "$u" && awk '/func \(LiveSessionTriggerJob\) UniqueConstraints\(\)/,/^}/' "$m" \| grep -Fq '"booking_id"' && awk '/func \(LiveSessionTriggerJob\) UniqueConstraints\(\)/,/^}/' "$m" \| grep -Fq '"tenant_id"' && grep -Eqi 'UNIQUE[[:space:]]*\([[:space:]]*tenant_id[[:space:]]*,[[:space:]]*booking_id[[:space:]]*\)' "$u" && echo OK` | `OK`, exit 0 |
| Build / static / gates | `cd apps/core && go build ./... && go vet ./...`; `go tool staticcheck -checks SA1019 ./internal/models ./internal/provision`; `node scripts/gate-doc-integrity.mjs --quiet`; `node scripts/gate-ticket-uniqueness.mjs`; `node scripts/gate-ticket-index-order.mjs` | BUILD_OK; VET_OK; staticcheck exit 0; doc-integrity `REGRESSION=0`, `VERDICT: PASS`; uniqueness `PASS` (690 ticket files, 397 unique numeric IDs, 0 duplicates); index-order `PASS` (690 scanned, 0 violations) |
| DDL render probe (disclosed) | throwaway `apps/core/internal/models/zz_render_probe_test.go`, `go test ./internal/models -run '^TestZZRenderProbe$' -count=1 -v`; deleted immediately, never staged | Bun v1.2.18 rendered `CREATE TABLE "live_session_trigger_job" ("id" uuid NOT NULL DEFAULT gen_random_uuid(), "tenant_id" text NOT NULL, "booking_id" uuid NOT NULL, "session_id" uuid NOT NULL, "workflow_id" text NOT NULL, "created_at" TIMESTAMPTZ NOT NULL DEFAULT now(), "processed_at" TIMESTAMPTZ, PRIMARY KEY ("id"))`. The composite UNIQUE is added in 000066 from the model's `UniqueConstraints()` literal (Bun's `CreateTable` has no struct-tag form for a composite pair); both deviations are disclosed in the up migration header. No runtime `TableIndex` descriptor was added — outside this half's named scope — flagged to the backend-lead as an open modeling question for already-materialized tenant schemas. |

**By addition (2026-11-27) — implementer (`database-modeling`) AC16 follow-up: runtime UNIQUE carrier for EXISTING tenant schemas. Pre-fix evidence is from HEAD `6cadc25dcb4738fbfff3a67940090bf8f9957d9b` (the prior evidence commit); post-fix evidence is from the working tree before this follow-up's landing commit:**

| Bar / gate | Command (bar body verbatim where applicable) | Output |
| --- | --- | --- |
| AC16 needles pre-fix | `git show HEAD:apps/core/internal/models/availability.go \| grep -Fq 'LiveSessionTriggerJobIndexes'`; same file with `grep -Eq 'Unique:[[:space:]]*true'`; `git show HEAD:apps/core/internal/models/tenant.go \| grep -Fq 'LiveSessionTriggerJobIndexes'` | exit 1, exit 1, exit 1 — all three new needles absent; `indisunique` already present (exit 0) as the inherited 207aa posture |
| AC16 post-fix | `cd apps/core && a=internal/models/availability.go && t=internal/models/tenant.go && grep -Fq 'LiveSessionTriggerJobIndexes' "$a" && grep -Eq 'Unique:[[:space:]]*true' "$a" && grep -Fq 'LiveSessionTriggerJobIndexes' "$t" && grep -Fq 'indisunique' "$t" && echo OK` | `OK`, exit 0 |
| Registry completeness | `cd apps/core && go test ./internal/models -run '^TestExtraDDLRenderers$' -count=1 -v` | `--- PASS: TestExtraDDLRenderers (0.00s)`, `ok github.com/csprng/core/internal/models`, exit 0 |
| Build / static | `cd apps/core && go build ./... && go vet ./...`; `go tool staticcheck -checks SA1019 ./internal/models ./internal/provision` | BUILD_OK; VET_OK; staticcheck exit 0 |
| Doc integrity | `node scripts/gate-doc-integrity.mjs --quiet` | `REGRESSION=0`, `VERDICT: PASS` (recorded below with the final ticket bytes) |
| Migration alignment | `grep -n 'CONSTRAINT' apps/core/migrations/000066_live_session_trigger_job.up.sql` | `live_session_trigger_job_tenant_id_booking_id_key` already matches the runtime `TableIndex.Name`; 000066 left unchanged |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-27 | project-manager | Cut: ticket authored, Status draft, P3 | AC1–AC5 written with command pass bars; 6 decision rows seeded; depends on 207aa + H5 |
| 2026-11-27 | database-modeling | Implementer, DATABASE/GO-FIRST CARRIER half; commit `bd8a08ca2a9bb16d288759624259827ca5fe617a` | AC9, AC10, AC11, AC12 green with verbatim bar outputs above; build/vet, scoped SA1019 staticcheck, doc-integrity `REGRESSION=0`, ticket uniqueness and index-order all green. No code-review grade claimed by the implementer — team lead owns QA review; Status stays `open`; AC1–AC8 and AC13–AC15 untouched for the backend lane. |
| 2026-11-27 | database-modeling | Implementer, AC16 runtime-carrier follow-up; this commit | AC16 `OK` exit 0 with all four needles proven absent at HEAD `6cadc25d` first; `TestExtraDDLRenderers` PASS; build/vet/scoped SA1019 staticcheck green; doc-integrity `REGRESSION=0`. Existing tenant schemas now receive the composite UNIQUE via `tenantExtraIndexes()` → `createIndexSQL` → `ensureTenantIndexes` fail-closed `pg_index.indisunique` probe. No code-review grade claimed by the implementer — team lead owns QA review; Status stays `open`. |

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
| `apps/core/internal/models/live_session_trigger_job.go` (database carrier half) | 2026-11-27 | `bd8a08ca2a9bb16d288759624259827ca5fe617a` |
| `apps/core/internal/models/tenant.go` (`TenantModels()` registration) | 2026-11-27 | `bd8a08ca2a9bb16d288759624259827ca5fe617a` |
| `apps/core/migrations/000066_live_session_trigger_job.up.sql` / `.down.sql` (database carrier half) | 2026-11-27 | `bd8a08ca2a9bb16d288759624259827ca5fe617a` |
| `docs/architecture/schema-erd.md` (AC11 same-commit refresh) | 2026-11-27 | `bd8a08ca2a9bb16d288759624259827ca5fe617a` |
| `docs/tickets/TKT-207ab-live-session-trigger-consumer.md` (AC9–AC12 ticks + Verification / Audit / Files rows) | 2026-11-27 | (this commit) |
| `apps/core/internal/models/availability.go` (`LiveSessionTriggerJobIndexes`, `Unique: true`) | 2026-11-27 | (this commit) |
| `apps/core/internal/models/tenant.go` (`tenantExtraIndexes()` registration of the runtime carrier) | 2026-11-27 | (this commit) |
| `apps/core/internal/models/availability_test.go` (registry-completeness pin for the new index's table) | 2026-11-27 | (this commit) |
| `apps/core/migrations/000066_live_session_trigger_job.up.sql` / `.down.sql` (name alignment checked; unchanged) | 2026-11-27 | (unchanged — no edit needed) |
| `docs/tickets/TKT-207ab-live-session-trigger-consumer.md` (AC16 by addition + Verification / Audit / Files rows) | 2026-11-27 | (this commit) |

## Risks / open questions

- **Media independence (ADR-052 D7).** If this lane is down, start/join must still work; no join path may read a session row or workflow state. A regression here is a P0-class availability defect.
- **Inherited relay residual (D9/Deferred 9).** The provider relay's warn-and-skip has no production discriminator; this ticket adds a production assertion for the **new** lane only and does not retrofit the provider lane.
- **Job-carrier migration is H5-gated.** No SQL until TKT-207ae names the executable carrier.
- **Idempotency is load-bearing.** Minting twice or treating `AlreadyStarted` as an error forks the workflow ID or blocks redelivery; AC3 is the gate.
- **ADR-052 is on user HOLD** — dispatch remains the user's explicit ruling after acceptance and H2.
- **By addition (2026-11-27) — ADR-052 HOLD DISCHARGED; this supersedes the bullet above, which stays byte-identical as landed cut-time history.** The user ruled 2026-11-27 verbatim: "ok accept ADR then begin 207ae/aa/ab/z in sequence". The architect recorded the acceptance at commits `03b62a9a` (ADR status + decision row) and `70d7e7bb` (session record); this ticket's header already reads `accepted`. This discharges the ADR-acceptance gate only — **H2** remains a separate gate and dispatch remains the user's explicit ruling. The earlier "on HOLD" text was true at cut and is retained, not rewritten.
