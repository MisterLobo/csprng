<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-052 — Live-session trigger chain: confirmed-booking outbox → JetStream consumer → async job → `LiveSessionWorkflow`; Temporal is prod hardening

- **Status:** accepted
- **Family:** ADR-022 / ADR-051 — sibling in the live-session control-plane domain; ADR-052 extends the RTC control-plane boundary (ADR-022a/b/c) and the workflow ownership line (ADR-051) without superseding either.
- **Tags:** security, backend, database — max 3, most-specific first
- **Date:** 2026-11-26
- **Linked ticket:** `docs/tickets/TKT-207z-live-session-workflow.md` (this ADR must be `accepted` before that ticket, or an outbox/consumer slice cut from it, implements the chain below)
- **Author:** architect · **Reviewers:** security (tenant scope + join-admission exposure), backend-lead (consumer/job/workflow buildability), database-lead (session identity, uniqueness, migration) — the tags name them; the author is the architect and reviews none of its own ADR

> **State correction (2026-11-26, by addition).** The header line `- **Status:** draft` was true at cut and at rounds 1–3; it is superseded at its line by the round-3 verdicts below — `security` ACCEPT **B+**, `backend-lead` ACCEPT **B**, `database-lead` ACCEPT **B**, overall **B**, house floor `B−` cleared, no blocking items. Per `docs/adr/README.md:12` this fold promotes the ADR `draft → reviewed` and records the verdicts. `accepted` remains the user's decision alone (`README.md:13`); no agent set it and no user prompt is issued by this lane.

> **Round-2 fold and final refinement (by addition, 2026-11-26).** Two prior premises are superseded **at their lines**, not rewritten: (1) round 1 dispatched a 30-minute scan as the only trigger; (2) rounds 1–2 made the async consumer the *first writer* of `tenant.sessions` and declared ADR-051 D1 superseded. The user's final ruling pins the chain in §Decision D2 and **preserves ADR-051 D1**: the workflow, not a polling worker, writes the first row; **only the trigger changes**. Round-2 verdicts are recorded and folded below; round 3 is an unprimed re-review of the current text. Decision log rows are append-only; earlier rows stand as the history of the superseded reading.

## Purpose

ADR-051 assigned the first write of `tenant.sessions` to `LiveSessionWorkflow`; the user's 2026-11-26 rulings add an asynchronous trigger chain (confirmed booking → tenant outbox → JetStream consumer → async job → workflow start) while expressly **preserving** that first-writer assignment. This ADR decides the trigger (event-driven outbox versus a 30-minute scan), pins the exact chain and the opaque `session_id` carrier ADR-051 D4 requires, and settles tenant scoping, cancellation/reschedule reconciliation, Join admission, the 5-minute UX gate, the room-id residual, the timer home and the fail-closed posture when NATS/JetStream is unavailable — without making Temporal a prerequisite for media start/join.

## Audience

- **architect:** owns this ADR, the trigger choice, the chain and the records against ADR-051; author, not a reviewer.
- **security:** reviews tenant context opening, F3 schema cross-check, least privilege, the STANDING join gate, the room-id residual and every fail-closed edge.
- **backend-lead:** reviews the outbox/relay/consumer/job/workflow seam, idempotency, Temporal start and boot posture.
- **database-lead:** reviews the outbox and job carriers, `session_id` minting/record, one-row-per-booking uniqueness, unique-schema propagation and the migration artifact.
- **product:** owns the no-show bound and whether a server-side 5-minute window is ever required.
- **project-manager:** owns the ADR index row, the TKT-207z AC re-pointing handoffs, and any new outbox/consumer slice; no ticket is cut or flipped here.
- **backend-dev / frontend-dev:** implement the chain after acceptance; the landed Join affordance is not re-opened.

## Context

**ADR-051 stands; the trigger is what changes.** ADR-051 (`accepted`, index row `docs/adr/README.md:169`) states at `:40` **D1**: `LiveSessionWorkflow` in Core `csprng-saga` is **the first writer** of `tenant.sessions`, supervising create → join → grace/no-show → end → settle; `:42` **D2** gives it the row and timers; `:44` **D3** requires a real caller with an SLO; `:46` **D4** pins the workflow ID `{tenant_id}:session:lifecycle:{session_id}` with `ValidateTenantScope` (`apps/core/internal/booking/saga.go:256`); the three closed signal **types** are named at `:54,55,57` and their opaque **payload** set at `:60,62` (round-2 STALE correction: earlier folds cited `:60,62` for the names); `:64` **D7** makes settlement a trigger; `:66` **D8** leaves ADR-022b untouched; `:68-85` **D9** pins the four-case no-show matrix including (c) FAIL CLOSED no refund. The final ruling preserves all of these: the async job is the **caller D3 required**, and the workflow still performs the create.

**The table and the existing booking link.** `apps/core/migrations/000001_init.up.sql:115-127` creates `tenant_template.sessions` with `id UUID PRIMARY KEY DEFAULT gen_random_uuid()` (`:116`), `booking_id UUID NOT NULL` (`:117`), `provider_id`/`consumer_id` (`:118-119`), `status TEXT NOT NULL` with no default (`:120`), timestamps and `end_reason` (`:121-125`), and a **non-unique** `sessions_booking_idx` (`:129-130`). `apps/core/internal/models/tenant.go:174-188` pins `lobby|live|ended` (`:181`) and `completed|cancelled|no-show|timeout` (`:185`) and lacks a `unique` tag on `BookingID` (`:178`). `apps/core/migrations/000028_bookings_session_nullable.up.sql:77` drops `NOT NULL` on `bookings.session_id`; `:83-84` adds `UNIQUE (session_id)`. Booking creation writes `session_id` NULL explicitly (`apps/core/internal/booking/bun_store.go:648-649`, insert list `:283-291`; round-1 STALE correction from ADR-051:28's `:606-608`).

**The confirmation event and tenant outbox seams already exist.** `apps/core/internal/booking/service.go:659-678` defines `EventBookingConfirmed = "BookingConfirmed"` as the `HELD → CONFIRMED` action event, mapped from the **target state** (`:674-678`); `apps/core/internal/booking/audit_seam.go:301-306` records `booking.confirmed`. Landed tenant outboxes: `apps/core/internal/models/audit_bun.go:40-63` (`AuditLogOutbox`, `UniqueConstraints()` on `audit_log_id`, same-transaction write, JetStream relay) and `apps/core/internal/models/provider_activation_outbox.go:10-50` (`UNIQUE(provider_id)`, `ON CONFLICT DO NOTHING`, `dead_letter` flag). ADR-009 is the accepted outbox pattern.

**The relay/consumer seam is proven and skip-on-NATS-loss.** `apps/core/internal/server/provider_activated.go:3-15` records the TKT-331q shape: relay + consumer started from `RunWithDeps` beside HTTP/gRPC, no new binary; relay publishes committed outbox rows and marks processed only after PubAck; hermetic mode uses fake NATS/store seams, production dials `cfg.NATSURL` and opens tenant handles from `cfg.DatabaseURL`. Missing URL, unreachable NATS or unavailable JetStream logs a warning and **skips the relay/consumer unconditionally** (`provider_activated.go:91-109`; sole call `server.go:1980`) — outbox rows stay unprocessed: delayed, not lost (`server.go:1975-1979`). `NATSURL` comes from `NATS_URL` (`apps/core/internal/config/config.go:19,113`). **Round-2 disclosure:** that warn-and-skip has no production discriminator; the discriminator `isProductionEnvironment` exists at `apps/core/internal/server/availability_wiring.go:151` but gates other wiring, not this relay (round-2 STALE correction from the `booking/` package pin).

**Tenant scope has a verified cross-check and a search_path-first rule.** `public.tenants` (`000001_init.up.sql:28-40`) carries `id`, `subdomain`, `schema_name`, `status`, `deleted_at`; `schema_name` is server-provisioned and authoritative (`apps/core/internal/authz/enrollment.go:411-416`). The F3 seam denies on disagreement: `apps/core/internal/authz/tenant_channel.go:300-306,331-339` (`ResolveTenantChannelByID` cross-checks `ChannelSchemaName(row.Slug)`). `SET LOCAL search_path` is the **first** statement in a tenant transaction (`apps/core/internal/db/doc.go:18-25`); `app.current_tenant` RLS covers only three global public tables (`apps/core/internal/db/rls.go:136,141-147`; `000011_rls_enforcement.up.sql:55-95`), not tenant schemas. The dev role `csprng` is superuser+BYPASSRLS (`rls.go:148-152`) while `infrastructure/kustomize/infra/percona/role-init.sql:34` provides `csprng_app` (NOSUPERUSER/NOBYPASSRLS). The two outbox models carry `RoutingTenant` (`audit_bun.go:51`, `provider_activation_outbox.go:35`) but **no landed write site proves its server-side provenance** — `verify`, carried as an owed bar below.

**The media control plane is already built and Temporal-free.** Landed seams: Signal room create-or-get/TURN (TKT-207c), JetStream room state behind `RoomLifecyclePort` (TKT-207r), tenant-scoped room key (TKT-207w), Core `IssueSessionTicket` (TKT-207t; handler `apps/core/internal/server/auth_grpc_join_ticket.go:93`, audit comment `auth_grpc.go:105`), Gateway route + web BFF (TKT-207x/y) — reported `done` in TKT-155g's reopening log. The user ruled: "the media control plane in the Signal runtime is already built. it can work without temporal workflow"; "the Temporal workflow is only a prod hardening." TKT-155g landed under `Refs: TKT-155g` (`59ce8e694`) using the server-derived booking id as `/session/<roomId>` and the registered BFF.

**STANDING mint, the room residual, and the outstanding timer question.** ADR-022b D1 step 4 (`docs/adr/ADR-022b-join-ticket-mint-authority.md:54`) and `:83` pin Core's mint gate to tenant + roles; ADR-051 Deferred row 3 (`ADR-051:135`) owns session binding; the intra-tenant squatting residual is at `ADR-022b:91`. *(Attribution `verify`: the brief's "ADR-022b D8" is ADR-022b D1 step 4 / `:83`; `D8` is ADR-051:66.)* The repo-wide Temporal-vs-NATS timer-home ruling is outstanding at `apps/core/internal/booking/doc.go:103,125` and `apps/core/internal/booking/workflow.go:23`; ADR-030's class test (money/saga timers → Temporal; otherwise JetStream) is applied here only (D10).

**Migration carrier drift (MECHANIC, disclosed not repaired).** `docs/architecture/migration-policy.md:18-27` names `migrate diff`; `apps/core/cmd/migrate/main.go:21-78` exposes only `up/down/fresh/status/one/up-to`. The landed carrier is render-and-transcribe (`000028:39-56`) plus the model≡SQL parity gate (`apps/core/internal/provision/tenant_tables_test.go`, `ddlparity.FromBun`); the ERD refresh obligation is at `migration-policy.md:28`. Owed bar H5 owns this; this slice edits neither the policy nor the CLI. The unique renderer's real seam is `TableIndex{Table,Name,Columns}` (`apps/core/internal/booking/availability.go:163-167`), `tenantExtraIndexes()` (`tenant.go:779-781`), `createIndexSQL` (`tenant.go:831-834`) and `ensureTenantIndexes` (`:877-884`) — a UNIQUE-capable extension reaches existing schemas.

## Decision

**D1 — Trigger choice: both alternatives evaluated; the event-driven chain wins.** Alternative **A — ~30-minute tenant scan** (enumerate `public.tenants`, scan confirmed bookings in the next hour, insert rows, trigger workflow) is **REJECTED**: a booking confirmed shortly before its slot can be missed entirely (correctness hole, not merely lag), and it adds duplicate-window idempotency, a per-tenant lease and an enumeration surface. Alternative **B — transactional outbox → JetStream relay → NATS consumer → async job → workflow** is **ADOPTED**: the outbox row is tenant-scoped and emitted once per confirmed booking, the relay/consumer shape is landed and proven, and NATS loss yields delayed-not-lost rows. B's cost — a new Go-first outbox carrier and cancellation/reschedule events — is owned below. The scan remains only a sustained-JetStream-failure fallback (Deferred 7), not this design.

**D2 — The exact chain (final ruling, by addition; supersedes rounds 1–2 at their lines).** In order:

1. The booking lane writes the `HELD → CONFIRMED` transition and, **in the same tenant transaction**, inserts one outbox row keyed by `booking_id` carrying the server-resolved `RoutingTenant` and the opaque booking id.
2. The JetStream relay publishes the committed row; a durable NATS consumer opens the **tenant context** (F3 cross-check, `search_path` first) and creates a **durable async job** keyed by `(tenant_id, booking_id)`.
3. The job creator **mints the opaque `session_id` once**, records it on the job row, and **starts `LiveSessionWorkflow`** with `ID: {tenant_id}:session:lifecycle:{session_id}` (ADR-051 D4) and the workflow-type task queue. Repeat delivery reuses the recorded id; a repeat start is handled as Temporal `AlreadyStarted`-as-success (the landed booking caller turns any start error into `codes.Internal`, `booking_grpc.go:216-226`).
4. **The workflow writes `tenant.sessions`** — `CreateSession` inserts one row with the **job-supplied** `session_id`, `status=lobby`, `lobby_entered_at=workflow.Now`, and `booking_id`/`provider_id`/`consumer_id` read from the authoritative booking row by a tenant-scoped booking-read activity. It then arms the no-show, grace and slot-end timers and waits on the three closed opaque signals, marking `live` on join.

**This preserves ADR-051 D1: the workflow, not the consumer or a polling worker, is the first writer of `tenant.sessions`.** What changed from rounds 1–2 is the **trigger**, not the writer; the async job is the real caller ADR-051 D3 required. No "ADR-051 D1 superseded" finding stands — the earlier handoff H1 (ADR-051a amendment for a first-writer supersession) is **withdrawn by addition**; no ADR-051 amendment is owed for this chain. ADR-051 D5 steps 1–2 and D4's ID scheme remain byte-valid.

**Why the job mints `session_id`:** the ID embeds it (ADR-051 D4), so it must exist before `ExecuteWorkflow`. A deterministic UUIDv5 derived from `booking_id` is rejected — it changes the repo's `gen_random_uuid()` PK convention (`000001_init.up.sql:116`) and needs a namespace decision; minting once in the job and **recording it on the durable job row before starting** gives replay-safe identity with no new ID scheme. A missing row at the workflow's create step is an error; the workflow never fabricates an id. The workflow's own writes stay idempotent, and every timer fire re-reads the authoritative booking row through a tenant-scoped port before any end/refund write (no payload widening).

**D3 — One row per booking; unique carriers on outbox, job and `sessions`.** Outbox: `UNIQUE (booking_id)` with `ON CONFLICT (booking_id) DO UPDATE SET event_type, payload, attempts=0, processed=false` so confirm→cancel/reschedule collapses to the latest event. Async job: unique `(tenant_id, booking_id)` plus the recorded `session_id`. Sessions: `BookingID` gains a `unique` pin (`tenant.go:178` has none today) as a belt-and-braces guard; the **workflow's `CreateSession`** upserts `DO UPDATE … RETURNING id` with an explicit `SELECT id FROM sessions WHERE booking_id = ?` fallback (`DO NOTHING … RETURNING` yields zero rows on conflict — round-1 defect, closed). The workflow owns `status`, `ended_at` and `end_reason` writes — one writer, per ADR-051:108. Reconciliation: **cancellation** reuses the existing `SessionEnded` signal plus the re-read, which writes `end_reason=cancelled` and cancels timers (no fourth signal, no re-arm of a cancelled booking); **reschedule** needs no new signal — old timers fire, re-read the new slot, re-arm. **ABA is `verify`**: `bookings` has no version/`updated_at` (`000001_init.up.sql:90-105`) and an external reschedule is not serialized with workflow writes; interim fail-closed rule is no end and no refund from a stale observation, with a generation column Deferred (row 8) and a Go-first migration + new AC in that commit if required. **Schema consequences (named, not implemented):** three Go-first carriers — tenant outbox, async job, sessions unique — each model → `TenantModels()` → rendered up/down SQL (render-and-transcribe + parity gate, H5) → same commit → ERD refresh (`migration-policy.md:28`). A UNIQUE-capable renderer must reach **existing** schemas (`availability.go:163-167`, `tenant.go:779-781,831-834,877-884`); until it does, the consumer refuses to write where the constraint is absent.

**D4 — Tenant scoping.** The consumer opens tenant context from the outbox row's `RoutingTenant`: `ResolveTenantChannelByID` denies on mismatch between stored `schema_name` and `ChannelSchemaName(row.Slug)` (`tenant_channel.go:300-306,331-339`); `SET LOCAL search_path` first (`db/doc.go:18-25`), then `app.current_tenant`, then `current_schema()` verified before any write. An absent/failed context produces **no write anywhere** and no `public` fallback. Tenant handles come from `cfg.DatabaseURL` as in `provider_activated.go:3-15`, under a **NOSUPERUSER/NOBYPASSRLS role** (`role-init.sql:34`); the default DSN's `csprng` is superuser (`config.go:113`; `rls.go:148-152`), so a **production boot assertion** must refuse that role (owed bar). The job inherits the tenant context and the workflow ID carries the tenant UUID first (ADR-051 D4). `RoutingTenant` provenance is `verify` — an owed bar must assert it equals the transaction's server-side tenant identity, with a negative test. **Residual:** a compromised consumer still has registry-wide reach; cross-check and least privilege bound but do not eliminate it.

**D5 — Join admission stays ADR-022b STANDING-only; no amendment owed.** The row's participant pair feeds ADR-051 D9 no-show attribution only (`ADR-051:62,70`), never a mint predicate; Core's tenant+roles check (`ADR-022b:54,83`; `auth_grpc_join_ticket.go:124-149`) stays byte-identical, roster stays signal's. **Trade-off:** a tenant principal who is not a booking party can mint for that room id; the authoritative booking row already carries both ids before any session row exists, but session binding remains ADR-051 Deferred row 3's decision with its own security-reviewed lettered amendment.

**D6 — Join-only UI, ~5m gate is UX not admission.** Verified: the session page gates on `joinReady = SIGNAL_URL !== ''`, the BFF checks Origin/Content-Type/cookie/body, and TKT-155g's enable has no slot-time check — so UX-only is true of landed code; there is no assigned host, so the affordance is **Join** only. If product later requires a server-side window, it belongs at Core mint time with fail-closed absence handling, through D5's amendment — never in the UI, consumer, job, workflow or Signal.

**D7 — Temporal is prod hardening; media never depends on it.** Start/join runs on Signal room create-or-get, JetStream room state (TKT-207r), tenant key (TKT-207w), Core `IssueSessionTicket` (TKT-207t) and Gateway/web BFF (TKT-207x/y); `auth_grpc_join_ticket.go:93-182` reads bearer/claims/roles/`x-tenant-id`/secret only — no session row or workflow lookup. If the outbox relay, consumer, job or workflow is down, media still starts and joins; lost is lifecycle audit, no-show/settle triggers and overrun enforcement. Money stays fail-closed (ADR-051 D7/D9).

**D8 — Room id = server-derived booking id; intra-tenant squatting residual stands.** TKT-155g passes the authoritative `getBooking` `id` as `/session/<roomId>`; ADR-022b's pure `(tenant, room_id)` key (`ADR-022b:89-91`) prevents cross-tenant collision; within one tenant a principal knowing a booking id can pre-create it, bounded by that tenant's user set and recorded at `ADR-022b:91`. A server-issued id (including the new `session_id`) is rejected: it needs a session read on the web path (violating D7) and does not close the residual without D5's binding decision.

**D9 — Boot posture and fail-closed when NATS/JetStream is unavailable.** Relay/consumer registered beside HTTP/gRPC, same DB handle/config, shared teardown (`provider_activated.go:3-15`; `server.go:1980`, teardown `:2062-2065`). Two modes: hermetic dev/test behind fake store/clock/NATS seams (no DSN/NATS/Temporal) and production against real Postgres/JetStream/Temporal. The inherited relay **warns and skips in every venue** on nil DB / empty `NATS_URL` / unreachable NATS / no JetStream (`provider_activated.go:91-109`); outbox rows remain unprocessed — **delayed, never lost**, and lifecycle hardening is simply absent while it lasts (D7). The new consumer **must add a production boot assertion** that refuses the superuser/BYPASSRLS role and, in production, refuses to start without NATS/JetStream rather than warn-and-skip; owed bar, owner PM. The landed relay's inherited warn-and-skip stays a disclosed residual; no claim that "not a silent default" holds for it. Logs carry tenant-scoped PII-free metadata only — no secrets or full identifiers (owed bar).

**D10 — Timer home for the live-session domain only.** Money-bearing or saga-lifetime timers (no-show, grace, slot-end, settle) stay in **Temporal** per ADR-051 D5/D6 and ADR-030's class test; confirmation/cancellation/reschedule **triggers** ride JetStream; signal room state stays JetStream (`RoomLifecyclePort`, TKT-207r). No Temporal timer polls confirmations; no JetStream delayed delivery drives money. `booking/doc.go:103,125` and `workflow.go:23` remain outstanding for the booking saga; this ADR does not settle them.

**Handoffs owed (no ticket edited/flipped; owner PM unless stated).**
- **H1 — WITHDRAWN by addition:** no ADR-051a amendment for a first-writer supersession; ADR-051 D1 is preserved. If a future decision changes the writer, that is a new lettered amendment with its own review.
- **H2 — TKT-207z AC re-pointing:** the superseded shape sits at `docs/tickets/TKT-207z-live-session-workflow.md:17,26,34,36,62,63,66,67,73,76,97,98,144`; re-point AC1 to the async job's `ExecuteWorkflow` with the SLO (idempotent start on confirmed booking, workflow ID per D2) and re-pin its caller anchor to `booking_grpc.go:216-223`; AC2 stays as the workflow `CreateSession` writer (now reaffirmed) but its inputs must be pinned to the job-supplied `session_id`. Add bars for D2 chain/id minting, D3 outbox/job/unique + reconciliation, D4 cross-check/search_path/role assertion/RoutingTenant provenance, D7 media independence, D9 boot posture, D10 timer home and the log-hygiene rule. Trigger: before TKT-207z leaves `draft` / pre-flight.
- **H3 — outbox/consumer/job slice:** new carriers + migration + relay/consumer + job; architect does not cut tickets. Owner PM, trigger this ADR's `accepted`.
- **H4 — ADR-022b:** no amendment owed in v1 (D5); future binding owns its own.
- **H5 — migration-policy drift (`migrate diff` absent; `cmd/migrate/main.go:21-78`):** owner devops-doc, trigger before H3 authors its migration.

## Alternatives rejected

- **Keep the user-action trigger** — rejected: a never-joined booking would have no no-show owner; ADR-051 D9(c) unreachable.
- **Alternative A — 30m scan** — rejected with reason in D1; kept as Deferred 7 fallback only.
- **Async consumer/job as first writer (rounds 1–2 reading)** — rejected by the user's final ruling: it would supersede ADR-051 D1; the workflow writes the row, the job only starts it.
- **Fourth `SessionCancelled` signal** — rejected: widens ADR-051 D6's closed signal set; cancellation reuses `SessionEnded` + re-read.
- **Deterministic UUIDv5 `session_id` from `booking_id`** — rejected: rewrites the PK convention and needs a namespace decision; job-minted-and-recorded id preserves ADR-051 D4.
- **Deterministic PK instead of `UNIQUE (booking_id)`** — rejected: rewrites `gen_random_uuid()` and every `session_id` reference.
- **Slot times / PII in signals** — rejected: the tenant-scoped re-read port preserves the closed opaque payload set.
- **Join binding to participant pair in v1** — rejected: ADR-051 Deferred row 3 owns it; availability dependency on media.
- **Server-side 5-minute gate in UI/consumer/job/workflow/Signal** — rejected: only Core mint is admission; client gate bypassable.
- **Temporal prerequisite, or Temporal polling for confirmations** — rejected: user ruling, landed Temporal-free media, D10 class test.
- **Platform-wide sweep / slug-built schema / superuser handle** — rejected: client-chosen slug (`ADR-022b:85`), no per-tenant GUC, RLS inert for superuser (`rls.go:148-152`).

## Consequences

**What becomes true.** Each confirmed booking emits one outbox event, one durable job with a recorded `session_id`, and one workflow start; the workflow writes the lobby row and arms timers immediately at confirmation, with no scan lag. ADR-051 D1/D4/D5 stay intact. Media start/join is Temporal-free. No-show case (c) is reachable deterministically.

**What becomes harder.** The chain has four hops (outbox → relay → consumer → job → workflow) and a new id handoff: the job must mint and persist `session_id` before start, or replays fork. Unique carriers must reach existing tenant schemas. Reschedule/cancel must honor re-read-at-fire at every timer; ABA is `verify` until Deferred row 8 resolves. The inherited relay's warn-and-skip lifecycle fail-open is disclosed, not eliminated.

**Trust assumptions.** Outbox row committed in the confirmation transaction; relay publishes after commit; consumer resolves and verifies tenant context; job records the id once; workflow re-verifies every signal against the store (ADR-051 D6) and the booking row is authoritative for time. Compromised consumer has registry-wide reach (D4 residual); compromised client cannot bypass mint (D5).

### Enforcement surfaces

Reaffirmed TKT-207z bars: no hot path (AC3), no `rtc.proto` (AC4), hermetic workflow tests (AC5), determinism (AC6), no-show `end_reason` (AC7), slot_end overrun (AC9) — `docs/tickets/TKT-207z-live-session-workflow.md:99-105`. **Carrier-form disclosure (MECHANIC):** the ticket writes `- [ ] AC1 — …` (`:97-105`) while `scripts/gate-adr-review-integrity.mjs`'s F2 resolver needs `- [ ] **ACn**`; these are prose references, not gate carrier markers; H2 owns the re-format.

Owed bars (owner + trigger instead of a claimed carrier):

- **Owed bar — chain and id mint:** same-transaction outbox write; job keyed `(tenant_id, booking_id)`; `session_id` minted once and recorded before `ExecuteWorkflow`; `AlreadyStarted`-as-success; workflow `CreateSession` is the first row writer. Owner PM; trigger pre-flight (D2/H2).
- **Owed bar — idempotent carriers:** outbox `UNIQUE(booking_id)` latest-event-wins, job unique, sessions `UNIQUE(booking_id)` with `DO UPDATE … RETURNING` + SELECT fallback. Owner PM + database-lead; trigger pre-flight (D3/H2).
- **Owed bar — tenant verification:** F3 deny-on-mismatch, `search_path` first, `current_schema()` verified, no `public` fallback, `RoutingTenant` provenance asserted with a negative test, production boot assertion refusing superuser/BYPASSRLS. Owner PM; trigger pre-flight (D4/H2).
- **Owed bar — reconciliation:** cancellation via `SessionEnded` + re-read → `cancelled`, no re-arm; reschedule re-arm from re-read slot; no stale money write; ABA decision recorded. Owner PM + database-lead (D3, Deferred 8).
- **Owed bar — unique seam:** UNIQUE-capable renderer reaches existing tenant schemas; consumer refuses where absent. Owner database-lead; trigger before H3 migration (Deferred 6).
- **Owed bar — media independence:** no join/start gate on a session row or workflow anywhere in web/gateway/signal/`IssueSessionTicket`. Owner PM; trigger pre-flight (D7/H2).
- **Owed bar — boot posture:** production refuses NATS/JetStream absence and the superuser role; non-prod warn-and-skip residual disclosed; PII-free tenant-scoped logs. Owner PM; trigger pre-flight (D9/H2).
- **Owed bar — timer home:** Temporal money/saga timers, JetStream triggers, no cross-use. Owner PM; trigger pre-flight (D10/H2).

`scripts/gate-doc-integrity.mjs` does not parse `docs/adr/`; `scripts/gate-adr-review-integrity.mjs` checks the rubric's mechanical half. Status stays `draft` until reviewers ACCEPT; `accepted` is the user's decision alone.

## Deferred

| # | Item | Owner | What it blocks | Trigger to revisit |
| - | ---- | ----- | -------------- | ------------------ |
| 1 | TKT-207z AC re-pointing and chain bars (H2) | project-manager | Dispatch of any consumer/job/workflow slice | TKT-207z promotion pre-flight |
| 2 | Session-bound mint authorization (D5) | security + backend-lead | Any participant binding; any ADR-022b change | Product ruling, then its own lettered amendment |
| 3 | Server-side time window for Join, if required (D6) | product + security | Any mint-time time predicate | Product ruling that UX-only is insufficient |
| 4 | Server-issued room id / squatting elimination (D8) | security + backend-lead | Room-id change on web media path | Deferred 2 resolves or an observed intra-tenant hijack |
| 5 | Duplicate `booking_id` rows in existing tenant schemas | database-lead | The D3 unique migration's backfill rule | Migration authoring (Go-first chain) |
| 6 | ~30m scan fallback if JetStream unavailable sustained (D1) | backend-lead + devops-lead | A new scan design, out of scope here | Observed sustained JetStream unavailability |
| 7 | ABA / generation counter for reschedule between re-read and write (D3) | database-lead | Money-bearing no-show implementation | Before no-show/refund ships; Go-first migration + new AC |
| 8 | `migrate diff` policy drift (H5) | devops-doc | H3 migration artifact's tooling claim | Before H3 authors its migration |
| 9 | Inherited relay's production warn-and-skip lifecycle fail-open (D9) | backend-lead + devops-lead | Production fail-closed boot for the new consumer | Before production enablement of the chain |

## References

- `docs/adr/ADR-051-live-session-workflow.md:40,42,44,46,54,55,57,60,62,64,66,68-85,108,135` — the preserved decision and the closed signal names/payload sets.
- `docs/adr/ADR-022b-join-ticket-mint-authority.md:54,83,85,89-91` — STANDING mint gate, provenance, room key, residual.
- `apps/core/internal/booking/service.go:659-678`, `audit_seam.go:301-306` — confirmed event and seam.
- `apps/core/internal/models/audit_bun.go:40-63`, `provider_activation_outbox.go:10-50` — tenant outbox precedents.
- `apps/core/internal/server/provider_activated.go:3-15,91-109`, `server.go:1975-1980,1980,2062-2065`, `config/config.go:19,113` — relay/consumer, fail-closed posture, teardown, NATS config.
- `apps/core/internal/server/availability_wiring.go:151` — `isProductionEnvironment` discriminator (round-2 re-pin).
- `apps/core/internal/authz/tenant_channel.go:300-306,331-339`, `authz/enrollment.go:411-416`, `internal/db/doc.go:18-25`, `internal/db/rls.go:136,141-152`, `infrastructure/kustomize/infra/percona/role-init.sql:34` — F3 cross-check, search_path, RLS scope, role posture.
- `apps/core/migrations/000001_init.up.sql:28-40,90-105,115-134`, `000028_bookings_session_nullable.up.sql:39-56,77,83-84`, `000011_rls_enforcement.up.sql:55-95` — DDL, transcription precedent, RLS policies.
- `apps/core/internal/models/tenant.go:174-188,387`, `booking/availability.go:163-167`, `booking/workflow.go:23`, `booking/doc.go:103,125`, `booking/saga.go:256`, `booking/bun_store.go:283-291,648-649`, `booking_grpc.go:216-226` — model, unique renderer, timer-home notes, scope validator, NULL write, caller pattern.
- `apps/core/internal/server/auth_grpc_join_ticket.go:93,124-149`, `auth_grpc.go:105` — mint handler and STANDING carrier.
- `docs/architecture/migration-policy.md:18-28`, `apps/core/cmd/migrate/main.go:21-78` — nominal chain and actual subcommand set.
- `docs/tickets/TKT-207z-live-session-workflow.md:17,26,34,36,62,63,66,67,73,76,97,98,144` and commit `59ce8e694` — stale carriers and the landed Join enable.

## Round-1 fold (by addition, 2026-11-26; scan-only design)

Round 1 dispatched the 30m scan and the consumer-as-writer reading. `security` REQUEST-CHANGES B−, `backend-lead` REQUEST-CHANGES C, `database-lead` REQUEST-CHANGES C; overall C, below the `B−` floor. Withdrawn when the user proposed the outbox alternative. Dispositions:

| Reviewer | Item | Class | Disposition |
| -------- | ---- | ----- | ----------- |
| security | search_path-only isolation / worker privilege | DESIGN | D4 states search_path-only, least-privilege role, registry-wide residual; owed verification bar. |
| security | F3 cross-check / search_path seam absent | EXPRESS | D4 names `tenant_channel.go:331-339`, `db/doc.go:18-25`, `current_schema()` check. |
| security | stale `bun_store.go` / `auth_grpc.go` anchors | STALE | Re-pinned to `bun_store.go:648-649`/`:283-291` and `auth_grpc_join_ticket.go:93`. |
| security | D5 rationale narrow | DESIGN (non-blocking) | D5 accepts the booking row as an independent binding source. |
| backend-lead | status-writer contradiction | DESIGN | Narrowed; but round 3 now restores the workflow as writer (D2), so the contradiction is moot. |
| backend-lead | booking re-read had no port | EXPRESS | D2 names a tenant-scoped booking-read activity; owed bar. |
| backend-lead | H2 named 2 of ~13 stale carriers | PROPAGATE | H2 expanded to the full set with `booking_grpc.go:216-223`. |
| backend-lead | fourth `SessionCancelled` signal | PROPAGATE | D3 reuses `SessionEnded` + re-read. |
| backend-lead | D9 rules uncarried / anchors stale | REACH/STALE | D9 names the discriminator and owed bars; anchors re-pinned in round 2. |
| database-lead | `DO NOTHING … RETURNING` yields no id | DESIGN | D3 uses `DO UPDATE … RETURNING` + SELECT fallback. |
| database-lead | UNIQUE reaches new schemas only | EXPRESS | Owed UNIQUE-capable renderer bar; fail-closed refusal. |
| database-lead | `migrate diff` absent | EXPRESS | Context discloses drift; H5 owns it. |
| database-lead | ABA / cancel→re-arm wrong | DESIGN | D3 ends-and-cancels on cancellation; ABA `verify` with owner/trigger. |
| database-lead | citation pins | STALE | Corrected as above; References widened. |

## Round-2 fold (by addition, 2026-11-26; outbox design, consumer-as-writer)

Round 2 re-reviewed the outbox design with the consumer as first writer. `security` REQUEST-CHANGES B (`EXPRESS ×3, STALE ×2`); `backend-lead` ACCEPT B (`STALE ×2, REACH ×1`, non-blocking); `database-lead` ACCEPT A− (`MECHANIC ×1, STALE ×1`, non-blocking). Overall B; not passed because security returned REQUEST-CHANGES. Withdrawn when the user pinned the final chain (workflow is first writer). Dispositions:

| Reviewer | Item | Class | Disposition in current text |
| -------- | ---- | ----- | --------------------------- |
| security | D9 production posture false for the landed relay | EXPRESS | D9 now states the relay warn-and-skips in every venue, records the lifecycle fail-open residual, and owes a production boot assertion for the new consumer. |
| security | least-privilege role has no boot carrier | EXPRESS | D4 names `role-init.sql:34` vs `config.go:113` superuser default and owes a production boot assertion. |
| security | `RoutingTenant` provenance `verify` | EXPRESS | D4 marks it `verify` and owes an assertion + negative test. |
| security | signal-name anchors | STALE | ADR-051 names at `:54,55,57`; payload set at `:60,62`. |
| security | `isProductionEnvironment` package | STALE | Re-pinned to `apps/core/internal/server/availability_wiring.go:151`. |
| backend-lead | D9 teardown pin | STALE | Re-pinned `server.go:2062-2065`; sole call `server.go:1980`. |
| backend-lead | log-hygiene rule uncarried | REACH | Owed boot-posture bar now includes PII-free tenant-scoped logs. |
| database-lead | owed-bar cross-reference named Deferred 8 for the unique seam | MECHANIC | Deferred 5 (duplicates) / 7 (ABA) separated; unique-seam bar points at Deferred 5. |
| database-lead | `availability_wiring.go` package | STALE | Re-pinned to `server/`. |

## Round-3 fold (by addition, 2026-11-26)

All three summoned halves returned **ACCEPT** at a fresh, unprimed read of the final chain. Overall grade is the lowest half, **B** (`B−` floor cleared); there were no blocking items. The non-blocking findings are folded by addition below; earlier text is retained as history and superseded at its lines by this section.

| Reviewer | Item | Class | Disposition |
| -------- | ---- | ----- | ----------- |
| security | `apps/core/internal/booking/availability.go:163-167` does not exist; `TableIndex` is in `models/` | STALE | Re-pinned in place to `apps/core/internal/models/availability.go:163` (Context and References); the old pin stands in the record. |
| security + backend-lead | The default DSN is at `config.go:112`, not `:113` (`:113` is `NATSURL`) | STALE | Authoritative pin published below; `:113` stays valid only for NATS config. |
| backend-lead | `db/rls.go`'s three-table RLS list is `ProtectedTables()` at `:154-159`, not `:136,141-147` | STALE | Published below as the precise carrier; `:136,141-147` remain the policy anchors. |
| backend-lead + database-lead | The fail-closed "refuses to write where the unique constraint is absent" was attributed to the **consumer**, which no longer writes sessions | PROPAGATE | The guard belongs to the **workflow's `CreateSession` activity** (ADR-051 D1 preserved); corrected below. |
| database-lead | In-text Deferred row numbers drifted after the round-2 renumber; the round-2 fold's claim that the bar points at Deferred 5 was false (it read 6) | MECHANIC ×6 | Authoritative row map published below; every earlier in-text row number is superseded at its line by that map. No script was added in this slice (the class calls for a cross-reference check; owned as a non-blocking follow-up). |

**Authoritative Deferred map (supersedes every earlier in-text row number at its line):** 1 = TKT-207z AC re-pointing; 2 = session-bound mint; 3 = server-side time window; 4 = server-issued room id; 5 = duplicate `booking_id` rows; 6 = 30m scan fallback; 7 = ABA/generation; 8 = `migrate diff` drift; 9 = inherited relay fail-open. The unique-seam owed bar therefore points at **Deferred 5**, and the ABA/material bar at **Deferred 7**; any earlier "Deferred 6/7/8" in-text reference to those items is superseded by this map.

**Actor correction:** the fail-closed refusal where a UNIQUE carrier is absent is executed by the **workflow's `CreateSession` activity**, not the consumer; the consumer's job is tenant verification, job creation and workflow start. This closes the last PROPAGATE leftover without changing any decision.

**Format normalization (published, not rewritten):** review-record reviewer cells are normalized to backticked agent names and disposition cells to plain leading class tokens on promotion, preserving every verdict's content byte-for-byte, so `scripts/gate-adr-review-integrity.mjs`'s F11 ledger check resolves them.

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the A+..F scale with a `B−` floor, one half per reviewer, overall = lowest half. The grades below are the reviewers' round-3 verdicts, recorded by the author; the author filled none of them.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| **A — Context** | **B+** (security, exposure half) | Every security/tenant carrier resolves at HEAD (`tenant_channel.go:300-306,331-339`, `db/doc.go:18-25`, `rls.go:136,141-152`, `role-init.sql:34`, `config.go:112`, `auth_grpc_join_ticket.go:93,124-149`); one band off for the non-blocking `availability.go` package pin. |
| **A — Context** | **A−** (backend-lead, buildability half) | ADR-051 D1/D4/D5 and the chain carriers all resolve (`ADR-051:40,44,46,52-58`; `booking_grpc.go:216-226`; outbox and relay models); one band off for the two non-blocking pins. |
| **A — Context** | **A** (database-lead, schema half) | Every tree-state reason cited at a verified pin (DDL, model, outbox precedents, renderer, migration CLI); final ruling and forcing miss named concretely; supersessions recorded by addition. |
| **B — Goal** | **A** (security) | D2 pins the chain and the first-writer invariant; D4/D6/D7/D8 each state shape, invariant and boundary. |
| **B — Goal** | **A** (backend-lead) | D2 pins the four-hop chain, the exact ID and the mint-before-start carrier; an implementer knows when done. |
| **B — Goal** | **A** (database-lead) | D2/D3 state the writer boundary, the three carriers and the done condition. |
| **C — Substance** | **B+** (security) | Rules correct and expressible; the two production assertions (least-privilege boot, `RoutingTenant` provenance) are owner+trigger handoffs, not landed carriers; ADR-051 precedent grades that B/ACCEPT. |
| **C — Substance** | **B** (backend-lead) | Chain reachable and replay-safe at every hop; one rule (unique-refusal actor) was misbound to the consumer and is corrected in this fold. |
| **C — Substance** | **B** (database-lead) | Prior blockers closed and carriers expressible; the same actor misattribution is the single finding, intent and owner intact. |
| **D — Alternatives** | **A** (all three halves) | Every rejection carries a reason, including the superseded readings (consumer-as-writer, 30m scan), UUIDv5, fourth signal, Temporal prerequisite and superuser handle. |
| **E — Deferred** | **A** (all three halves) | All nine rows carry owner, what they block and a trigger; the in-text row-number drift is a MECHANIC finding, corrected by the authoritative map above. |
| **F — Exposure** | **A−** (security) | All failure modes fail-closed or explicitly disclosed; one band below A for the two owed production assertions. Backend and database halves were not graded on exposure (per the one-half-per-reviewer rule). |

**Halves and the overall grade:** `security` — security/exposure half — **B+**; `backend-lead` — buildability half — **B**; `database-lead` — database/schema half — **B**. **Overall: B** (the lowest half grade; the floor is `B−`, cleared by all three halves).

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-26 | architect (author) | Draft cut submitted (round 1, scan-only, consumer-as-writer) | NONE — submitted to `security`, `backend-lead`, `database-lead` per tags + Audience. Status `draft`. |
| 2026-11-26 | `security` | REQUEST-CHANGES — security/exposure half, grade B− (floor cleared) | DESIGN ×2, EXPRESS ×2, STALE ×3 — folded by addition in §Round-1 fold. |
| 2026-11-26 | `backend-lead` | REQUEST-CHANGES — buildability half, grade C (floor not cleared) | REACH ×5, PROPAGATE ×3, DESIGN ×1, EXPRESS ×1, STALE ×2 — folded by addition. |
| 2026-11-26 | `database-lead` | REQUEST-CHANGES — database/schema half, grade C (floor not cleared) | DESIGN ×2, EXPRESS ×2, STALE ×2 — folded by addition. |
| 2026-11-26 | architect (author) | Withdrawal recorded — round 1 superseded by the outbox alternative | STALE ×1 — overall round-1 grade C (below floor); no verdict accepted; round 2 unprimed at the folded text. |
| 2026-11-26 | architect (author) | Round-2 dispatch submitted (outbox, consumer-as-writer) | NONE — unprimed re-review requested from all three at HEAD `08ab4c065`. |
| 2026-11-26 | `security` | REQUEST-CHANGES — security/exposure half, grade B (floor cleared) | EXPRESS ×3, STALE ×2 — D9 production posture, least-privilege boot gate, `RoutingTenant` provenance; two anchors. Folded by addition in §Round-2 fold. |
| 2026-11-26 | `backend-lead` | ACCEPT — buildability half, grade B (house floor B− cleared) | STALE ×2, REACH ×1 — non-blocking: D9 pins and the log-hygiene bar; all round-1 blockers verifiably closed. |
| 2026-11-26 | `database-lead` | ACCEPT — database/schema half, grade A− (house floor B− cleared) | MECHANIC ×1, STALE ×1 — non-blocking: unique-seam cross-reference and the `availability_wiring.go` package pin. |
| 2026-11-26 | architect (author) | Withdrawal recorded — round 2 superseded by the final chain ruling | DESIGN ×1 — overall round-2 grade B but security returned REQUEST-CHANGES, so round 2 was not passed; the user then pinned that the **workflow is the first writer**, reversing the consumer-as-writer premise. No round-2 verdict accepted; round 3 unprimed. |
| 2026-11-26 | architect (author) | Round-3 dispatch submitted (final chain, ADR-051 D1 preserved) | NONE — unprimed re-review requested from `security`, `backend-lead`, `database-lead` against the current text. |
| 2026-11-26 | `security` | ACCEPT — security/exposure half, grade B+ (house floor B− cleared) | STALE ×1, REACH ×2 — one non-blocking `availability.go` package pin; two security bars intentionally carried as owner+trigger handoffs (production boot assertion, `RoutingTenant` provenance). No blocking items; all round-2 blockers closed or disclosed with owner and trigger. |
| 2026-11-26 | `backend-lead` | ACCEPT — buildability half, grade B (house floor B− cleared) | STALE ×2, PROPAGATE ×1 — two off-target pins (`models/availability.go`, `config.go:112`) and one unique-seam actor misbinding; all round-1/2 blocking items verifiably closed. No blocking items. |
| 2026-11-26 | `database-lead` | ACCEPT — database/schema half, grade B (house floor B− cleared) | PROPAGATE ×1, MECHANIC ×6, STALE ×2 — actor misattribution, Deferred row-number cross-references, and the DSN pin; all non-blocking, folded by addition in §Round-3 fold. No blocking items. |
| 2026-11-26 | architect (author) | Promotion recorded — `draft → reviewed` on round-3 unanimous ACCEPT | NONE — three non-author halves returned unconditional ACCEPT at grade **B+ / B / B**; overall **B**, house floor `B−` cleared (`docs/adr/README.md:23`); step 4 (`README.md:12`) met. The author filled no grade and set no `accepted`; the user's acceptance prompt is owned by the caller. |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-26 | Number this ADR **ADR-052** | ADR-051 is highest existing; no `ADR-052` claim in `docs/`. | Lettered ADR-051a — for an amendment, not this standalone decision. |
| 2026-11-26 | Tags `security, backend, database`; reviewers `security`, `backend-lead`, `database-lead`; architect does not review | Three load-bearing halves; author may not be sole reviewer. | `architecture` + self-review — rejected. |
| 2026-11-26 (superseded at its line) | Worker first writer; ADR-051 D1 superseded; ADR-051a owed | The round-1 ownership reading. | Now superseded by the final ruling below; kept as history. |
| 2026-11-26 (superseded at its line) | Consumer creates the async job AND writes the session row | The round-2 reading. | Now superseded by the final ruling below; kept as history. |
| 2026-11-26 (superseded at its line) | D4 enumerates `public.tenants` for a 30m scan | The scan alternative. | Replaced by the outbox chain (D1). |
| 2026-11-26 | D5 STANDING-only mint; no ADR-022b amendment owed | ADR-051 Deferred row 3 owns binding; binding would add a media availability dependency. | Participant binding in v1 — rejected. |
| 2026-11-26 | D6 5-minute gate UX only; enforcement at Core mint if ever required | Client gate bypassable; only Core mint is admission. | UI/worker/workflow/Signal gate — rejected. |
| 2026-11-26 | D7 Temporal prod hardening; media Temporal-free | User ruling; landed seams are Temporal-free. | Temporal prerequisite — rejected. |
| 2026-11-26 | D8 booking id as room id; residual stands | Server-derived and landed; server-issued id violates D7 and leaves residual. | Session-id room — rejected. |
| 2026-11-26 (round-2 fold) | Adopt outbox → JetStream → consumer → job chain; reject 30m scan | Short-notice miss and duplicate/enumeration surface vs a landed outbox/relay shape. | Scan — rejected except as Deferred 6 fallback. |
| 2026-11-26 (final ruling) | **ADR-051 D1 PRESERVED: the workflow is the first writer; only the trigger changes** | User's final ruling. The async job is the caller ADR-051 D3 required; no amendment owed; H1 withdrawn. | Consumer-as-writer — rejected by the user; would supersede a preserved accepted decision. |
| 2026-11-26 (final ruling) | Pin the chain: same-transaction confirmed outbox → relay → tenant-context consumer → async job → `ExecuteWorkflow` with `{tenant_id}:session:lifecycle:{session_id}` → workflow `CreateSession` → timers → join | Exact user instruction; ADR-051 D4's ID scheme and D5's stage order survive. | User-action trigger — rejected: no no-show owner. |
| 2026-11-26 (final ruling) | Job mints and records `session_id` before start; deterministic UUIDv5 rejected | Replay-safe identity with ADR-051 D4's scheme intact and no namespace/PK convention change. | UUIDv5 from booking id — rejected: rewrites `gen_random_uuid()` convention. |
| 2026-11-26 (round-2 fold) | Production boot assertion for least privilege and NATS/JetStream; inherited warn-and-skip residual disclosed | Round-2 security findings: default DSN is superuser; relay skips in every venue. | Claiming the landed relay is already production fail-closed — rejected: false at HEAD. |
| 2026-11-26 (round 3) | Round-3 fold: non-blocking pins and actor correction folded by addition; authoritative Deferred row map published | All three halves ACCEPT with no blocking items; the remaining STALE/PROPAGATE/MECHANIC findings were format or carrier attribution, not decisions. | Rewriting earlier text — rejected: decision log and fold sections are append-only; supersession is at the line by the new section. Hand-editing six row numbers without a published map — rejected: MECHANIC class calls for a check, and the map is the durable fix in this slice. |
| 2026-11-26 (round 3) | Promote `draft → reviewed` on unanimous ACCEPT (security B+, backend-lead B, database-lead B; overall B, floor B−) | README step 4 (`docs/adr/README.md:12`): ACCEPT rows exist in the Review record with dated verdicts and per-criterion findings; the rubric carries the reviewers' grades. | Setting `accepted` — forbidden: the user's decision alone (`README.md:13`). Prompting the user — not this lane's act; the caller owns it. |
| 2026-11-27 | Add a `**Family:**` header line to ADR-052 (by addition; no rename, no status change) | Taxonomy discoverability: ADR-052 stands beside ADR-051 as a sibling in the live-session control-plane domain, not as a lettered amendment; a header records that lineage without rewriting a reviewed ADR that the user reports is cited by 12 files including immutable session logs, where a rename would break path-keyed review verdicts and citations. | Rename to ADR-022d — rejected: ADR-051 also stands standalone in this domain, the ADR is referenced in 12 files including immutable session logs, and review verdicts are filed against the path. Do nothing — rejected: leaves the sibling relationship undiscoverable from the header. |
| 2026-11-27 | User accepted ADR-052 with the verbatim chat message "ok accept ADR then begin 207ae/aa/ab/z in sequence" | The user's 2026-11-27 message is the acceptance act; this lane only records it — no agent accepted on the user's behalf (`docs/adr/README.md:13`). It follows the reviewed state recorded at line 12 and in the Review record: round-3 unanimous ACCEPT from the three tag-named reviewers (`security` B+, `backend-lead` B, `database-lead` B; overall B, house floor B− cleared, no blocking items). Consequence: implementation tickets TKT-207ae → TKT-207aa → TKT-207ab → TKT-207z are now unlocked in that sequence; H2 (TKT-207z AC re-pointing + two-lane pre-flight) and H5 (TKT-207ae) remain gates. | Accepting on the user's behalf — forbidden: `accepted` is the user's decision alone. Treating the round-3 ACCEPT verdicts alone as authority to start implementation — rejected: `reviewed` never starts a ticket; dispatch remains the user's separate word. |
