<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331q — ProviderActivated NATS migration (retire poller)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database, architecture
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`
- **Parent:** [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md)

## Goal

`provider.activated` reaches the post-activation sync (embedding + graph) through durable NATS JetStream delivery instead of the `provider_activation_outbox` poller: the existing Core service publishes each committed activation to JetStream under tenant publish discipline, a durable consumer goroutine in that same Core service runs the landed `SyncProvider`, and `cmd/provider-sync` plus the `PollOnce` poller are retired only after the outbox backlog is drained or explicitly dropped by a recorded decision — never stranding unprocessed rows with no drainer.

## Background / context

- [TKT-331g](TKT-331g-async-post-activation-sync.md) (`done`, closed at `f8fe7b856`) built the donor: `ProviderActivationOutbox` (`apps/core/internal/models/provider_activation_outbox.go`, `UNIQUE(provider_id)`, `event_type` default `'provider.activated'`), `providersync.SyncProvider`, `PollOnce` (`apps/core/internal/providersync/poller.go`), and the `cmd/provider-sync` binary (Deployment in `infrastructure/kustomize/base/core.yaml`, built in `core.Dockerfile`). This ticket migrates delivery, it does not rebuild the sync.
- The durable-delivery precedent is the audit pipeline: JetStream stream config + `EnsureStream` (`apps/core/internal/audit/relay/stream.go`, `StreamName = "AUDIT"`, file storage, `Duplicates: 2 * time.Minute`), the `NATSClient` testable seam (`apps/core/internal/audit/relay/nats.go`), durable consumer config with explicit ack and `MaxDeliver: 3` (`stream.go` `ConsumerConfig`), tenant-scoped subjects `audit.<slug>.<event_type>` (`nats.go` `SubjectFor`), and the Core config `NATSURL` (`apps/core/internal/config/config.go:56`, `GetEnv("NATS_URL", "nats://localhost:4222")`).
- Parent: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md).

## Scope

- In scope:
  - JetStream delivery of `provider.activated`: a `PROVIDER` stream (or the landed stream pattern, named at implementation) ensuring subjects `provider.<tenant-slug>.provider.activated`, payload `{"provider_id": "<uuid>", "tenant_id": "<tenant-id>"}` (the TKT-331g contract, byte-identical), dedup header `Nats-Msg-Id: provider.activated:<provider_id>` mirroring `UNIQUE(provider_id)`.
  - Tenant publish discipline: the publisher derives the slug from the row's tenant context (never a caller-supplied slug), publishes only for rows the release transaction committed, and marks `processed` only after the JetStream publish ack.
  - Consumer handler as a goroutine in the existing Core service (`apps/core/internal/server/server.go` `RunWithDeps`), reusing `providersync.SyncProvider` unchanged; durable consumer `provider-activated-core`, `AckExplicitPolicy`, `MaxDeliver: 3`, explicit ack only after `SyncProvider` returns.
  - The drain-or-drop transition gate (§Implementation details) and retirement of `cmd/provider-sync`, `PollOnce`, and the `provider-sync` Deployment after it clears.
  - Hermetic tests (fake `NATSClient`-style seam, fake `SyncProvider` deps) for publish subject/dedup, consumer ack, dead-letter, and the active-only gate.
- Out of scope / non-goals:
  - The release transaction (producer, NOT PRESENT — owner architect + backend-lead, tracked by [TKT-331l](TKT-331l-general-release-transaction.md)): this ticket publishes only; it builds no release, inserts no `active` write, and changes no producer contract. The outbox row remains the committed-activation record this ticket publishes from.
  - The batch CLI (`cmd/sync`, TKT-271) and the embedding ingest seam (`PersistEmbeddings`, TKT-106n) — consumed unchanged.
  - A separate Deployment or binary for the handler — explicitly rejected; the handler lives in the existing Core process.
  - Changing `SyncProvider` semantics (embedding/graph legs, skip-and-log, active-only gate) — consumed, never rewritten.

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
| --- | --- | --- |
| Release transaction + `active` write + outbox insert | NATS publish of the committed row only | [TKT-331l](TKT-331l-general-release-transaction.md) / architect + backend-lead own the producer; this ticket never builds it |
| `provider_activation_outbox` model + `UNIQUE(provider_id)` | Publishing from it; the drop path (model removal + generated down migration + ERD, same commit, per migration policy) if the recorded decision chooses it | [TKT-331g](TKT-331g-async-post-activation-sync.md) (`done`, `f8fe7b856`) owns the landed model; this ticket only consumes or, on the drop path, removes it |
| `providersync.SyncProvider` + `Deps` seams | The JetStream consumer calling it per message | [TKT-331g](TKT-331g-async-post-activation-sync.md) owns the sync semantics; this ticket never changes them |
| JetStream stream/consumer pattern (`audit/relay`) | The `PROVIDER` stream + durable consumer, mirroring the pattern | Audit pipeline owns its `AUDIT` stream; this ticket never shares or widens it |
| Core service lifecycle (`server.go` `RunWithDeps`) | Starting the relay + consumer goroutines, graceful drain on shutdown | Server owners own the process; this ticket adds goroutines only |

## Implementation details

- **Stream (committed):** stream name `PROVIDER`, subjects `provider.>`, `FileStorage`, `LimitsPolicy`, `MaxAge` 7 days, `MaxBytes` 5GB, `MaxMsgSize` 8MB, `Duplicates: 2 * time.Minute` — the `StreamConfig` values at `audit/relay/stream.go`, per-stream (a `PROVIDER` stream, never the `AUDIT` stream widened). Created/updated idempotently via `EnsureStream` at Core startup.
- **Subject + payload (committed):** subject `provider.<tenant-slug>.provider.activated` (slug from the tenant context of the committed row, per the `SubjectFor` pattern at `audit/relay/nats.go`); payload bytes are the row's stored `payload` verbatim (`{"provider_id": ..., "tenant_id": ...}`); headers carry `Nats-Msg-Id: provider.activated:<provider_id>` (dedup collapses redelivery at the stream) and `tenant_id: <tenant-id>`.
- **Publisher relay (committed):** a goroutine in the Core service lists unprocessed outbox rows (the landed `OutboxStore.ListPending` shape), publishes each with the subject above, and calls `MarkProcessed` only after the `PubAck`; a publish failure leaves the row unprocessed for the next relay pass (never marked, never dropped). This relay is the only writer of `processed` after this ticket.
- **Consumer (committed):** a second goroutine in the Core service holding durable consumer `provider-activated-core` on the `PROVIDER` stream (`AckExplicitPolicy`, `MaxDeliver: 3`, `AckWait: 30s`, `DeliverAllPolicy`, mirroring `ConsumerConfig` at `stream.go`); per message it decodes `provider_id`/`tenant_id`, re-reads the provider row through `SyncProvider` (which enforces the active-only gate), and acks only on `nil`; `ErrProviderNotActive` acks with no retry (processed-no-retry, the TKT-331g rule); any other error nacks for redelivery and, at the third delivery, the message is dead — logged once with `provider_id` and the error, never acked silently and never blocking registration.
- **Preserved TKT-331g contracts (committed):** idempotency `UNIQUE(provider_id)` (one activation sync per provider, ever — dedup header + `SyncProvider` idempotence); dead-letter at 3 attempts/deliveries (poison stops); skip-and-log per leg (embedding/graph failures never reach registration); active-only gate (non-active/missing provider never syncs, acked no-retry). The hermetic tests at AC4 pin each against the consumer, not the retired poller.
- **Drain-or-drop transition (committed, user steer 2026-11-10):** retiring the poller must never strand unprocessed `provider_activation_outbox` rows with no drainer. Plan step 1 audits the backlog (`SELECT count(*) FROM <tenant>.provider_activation_outbox WHERE processed = false` per tenant, counts recorded in the Decision log). The ticket then takes exactly one recorded path: (a) **drain** — run the landed `PollOnce` (the `provider-sync` binary, still present) until every tenant reports zero unprocessed rows, evidence pasted in Verification, then retire; or (b) **drop** — after NATS is live and the relay has published every committed row, remove the model, generate the down migration via `migrate diff`, refresh `docs/architecture/schema-erd.md`, all in one commit per `docs/architecture/migration-policy.md` §1, with a dated Decision-log row stating the drop and its reason. A retirement commit whose Verification shows unprocessed rows with neither drain evidence nor a drop row is refused.
- **Retirement (committed):** delete `apps/core/cmd/provider-sync/`, delete `PollOnce` (and only `PollOnce` — `OutboxStore`, `SyncProvider`, `Deps` stay), delete the `provider-sync` Deployment from `infrastructure/kustomize/base/core.yaml`, remove the `provider-sync` build line from `core.Dockerfile`, and remove the Tiltfile tracking line. `kubectl kustomize` must render zero `provider-sync` workloads after.
- **No separate Deployment (committed):** both goroutines start from `server.go` `RunWithDeps` (beside the existing servers), read `config.NATSURL` (`config.go:56`), and drain on context cancellation; no new binary, no new Deployment, no new image.

## Plan

1. Backlog audit + drain-or-drop decision: count unprocessed rows per tenant, record counts here, and append the dated Decision-log row choosing drain (a) or drop (b) before any retirement edit.
2. JetStream publisher relay + consumer goroutine in the Core service reusing `SyncProvider`; `PROVIDER` stream ensured at startup.
3. Hermetic tests for subject/dedup, consumer ack, dead-letter, active-only gate, and relay mark-after-ack (fake NATS seam, no infra).
4. Execute the recorded transition (drain via `PollOnce` to zero, or the single-commit drop), then retire `cmd/provider-sync`, `PollOnce`, the Deployment, Dockerfile line, and Tiltfile line.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./apps/core/internal/providersync/ ./apps/core/internal/server/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./apps/core/internal/providersync/ ./apps/core/internal/server/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Cut as TKT-331q, lettered child of parent TKT-331 (next free letter after 331p, verified by `ls docs/tickets/TKT-331*`) | The poller-to-NATS migration rides the same D4 release transaction family as TKT-331g (the donor, `done` at `f8fe7b856`) and TKT-331l (the producer); a lettered child keeps family sequencing and the parent's composed close bar | Top-level TKT-NNN — rejected: loses family sequencing. Folding into TKT-331g — rejected: 331g is `done`; reopening it rewrites its close. Folding into TKT-331l — rejected: 331l owns the producer transaction, this ticket owns only delivery |
| 2026-11-10 | Priority P3, Type feature, Tags backend/database/architecture, Status draft | README bands: P3 = enabling work on an accepted decision, nothing currently broken — the poller drains today, so this is a delivery migration while other work waits. Matches the TKT-331 family (parent + 331a–331g, 331l, 331n, 331p all P3). Draft because this cut is unreviewed — promotion runs the pre-flight loop, never this commit | P1 — rejected: no live-path defect (the poller works). P5 — rejected: this changes delivery semantics (durable JetStream, goroutine lifecycle), not just enablement. Open — rejected: draft blocks dispatch until the promotion loop accepts |
| 2026-11-10 | Handler as a goroutine in the existing Core service; no separate Deployment | The consumer needs `SyncProvider`, `TenantDBOpener`, and `config.NATSURL` — all already in the Core process; a second binary would duplicate the poller topology this ticket retires and add a second deployable for one consumer | Separate `provider-activated` Deployment — rejected: second image/build graph for one goroutine, against the core-image precedent 331g already set. Publishing from the release transaction directly — rejected: the producer is NOT PRESENT (TKT-331l); publishing from the committed outbox row keeps the event impossible for uncommitted activations |
| 2026-11-10 | Drain-or-drop gate: retirement is refused while unprocessed rows exist without drain evidence or a recorded drop decision | Retiring `PollOnce` removes the only drainer of `provider_activation_outbox`; a silent retire strands rows with no consumer and no error. The gate makes the transition explicit: audit counts first, then exactly one recorded path — drain to zero via the landed `PollOnce`, or drop the table in a single migration-policy commit after NATS is live | Retiring on a schedule with no backlog check — rejected: strands rows. Keeping the poller forever as a fallback — rejected: two drainers of one table double-deliver. Dropping the table without the recorded decision row — rejected: silent data loss with no audit trail |
| 2026-11-10 | Scaling win recorded: NATS removes the `provider_activation_outbox` tenant-schema backfill (`EnsureTenantSchema` on every tenant) — the publish path needs no per-tenant table | Every new `tenant_template` table must be materialized on every existing tenant via `EnsureTenantSchema` (`apps/core/internal/provision/provisioner.go:520`, table census `apps/core/internal/provision/tenant_tables_test.go:240` lists `000047_provider_activation_outbox`): cost grows with tenant count on every tenant creation and backfill. JetStream delivery carries the activation in the stream, not in a per-tenant Postgres table, so once the drain-or-drop gate clears, the model, its `TenantModels()` registration, and the per-tenant backfill obligation all leave the tree — the migration scales with stream retention, not with tenant count. This win is only banked on the drop path; the drain path keeps the table (and the backfill) until a later drop | Keeping the outbox table permanently as the publisher source — rejected: pays the per-tenant backfill forever for a transport the stream now owns. Treating the backfill removal as automatic on retire — rejected: it lands only on the recorded drop path in one migration-policy commit |

## Acceptance criteria

- [ ] AC1 — JetStream stream config pinned: `rg -c 'StreamName = "PROVIDER"' apps/core/internal/providersync/` → exit 0 with ≥ 1 match, AND `rg -c 'Duplicates:' apps/core/internal/providersync/` → exit 0 with ≥ 1 match.
- [ ] AC2 — Tenant publish discipline pinned: `rg -c 'func TestNatsPublishSubjectAndDedup' apps/core/internal/providersync/` → exit 0 with ≥ 1 match, AND `go test ./internal/providersync/ -run '^TestNatsPublishSubjectAndDedup$' -v -count=1` (cwd `apps/core`) → exit 0 with exactly 1 `--- PASS` line; the test asserts subject `provider.<slug>.provider.activated` and `Nats-Msg-Id provider.activated:<provider_id>`.
- [ ] AC3 — Consumer durable ack pinned: `rg -c 'provider-activated-core' apps/core/internal/providersync/` → exit 0 with ≥ 1 match, AND `go test ./internal/providersync/ -run '^TestNatsConsumerAcksAfterSync$' -v -count=1` (cwd `apps/core`) → exit 0 with exactly 1 `--- PASS` line; the test asserts ack only after `SyncProvider` returns `nil`.
- [ ] AC4 — TKT-331g contracts preserved under the consumer: `go test ./internal/providersync/ -run '^TestNats(DeadLettersAfterThree|SkipsNonActiveNoRetry|EmbeddingFailureStillSyncsGraph|RerunIsIdempotent)$' -v -count=1` (cwd `apps/core`) → exit 0 with exactly 4 `--- PASS` lines (dead-letter at 3, active-only no-retry, skip-and-log, idempotent rerun).
- [ ] AC5 — Core-service goroutine, no separate Deployment: `rg -c 'provider-activated-core|ProviderActivated' apps/core/internal/server/` → exit 0 with ≥ 1 match (the handler is wired in the existing Core service), AND `kubectl kustomize infrastructure/kustomize/base 2>/dev/null | grep -c 'provider-sync'` → exit 0 with exactly `0` (no `provider-sync` workload renders).
- [ ] AC6 — Poller retired: `rg -c 'func PollOnce' apps/core/internal/providersync/` → exit 1 (no matches), AND `test ! -d apps/core/cmd/provider-sync` → exit 0.
- [ ] AC7 — Drain-or-drop gate cleared: `rg -c 'drain-or-drop\|Drain-or-drop' docs/tickets/TKT-331q-provider-activated-nats-migration.md` → exit 0 with ≥ 2 matches (the gate text plus the recorded Decision-log row), AND the Verification section pastes either zero-unprocessed counts per tenant or the drop decision row reference.
- [ ] AC8 — Static gate clean: `go vet ./internal/providersync/ ./internal/server/` (cwd `apps/core`) → exit 0.

## Verification

```
AC1  rg -c 'StreamName = "PROVIDER"' apps/core/internal/providersync/  → exit 0, ≥1 match; rg -c 'Duplicates:' → ≥1
AC2  go test ./internal/providersync/ -run '^TestNatsPublishSubjectAndDedup$' -v -count=1  → exit 0, exactly 1 PASS
AC3  go test ./internal/providersync/ -run '^TestNatsConsumerAcksAfterSync$' -v -count=1  → exit 0, exactly 1 PASS
AC4  go test -run '^TestNats(DeadLettersAfterThree|SkipsNonActiveNoRetry|EmbeddingFailureStillSyncsGraph|RerunIsIdempotent)$'  → exit 0, exactly 4 PASS
AC5  kubectl kustomize infrastructure/kustomize/base | grep -c 'provider-sync'  → 0
AC6  rg -c 'func PollOnce' apps/core/internal/providersync/  → exit 1; test ! -d apps/core/cmd/provider-sync  → exit 0
AC7  backlog counts per tenant (drain path) or drop decision row (drop path) pasted here
AC8  go vet ./internal/providersync/ ./internal/server/  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | project-manager | Ticket cut: `docs/tickets/TKT-331q-provider-activated-nats-migration.md` + parent map row + index row | draft; next free letter 331q verified by `ls docs/tickets/TKT-331*`; anchors verified against the tree (config.go:56, stream.go, models/provider_activation_outbox.go); no code, no ACs ticked |

## Risks / open questions

- **Backlog window:** between the backlog audit (Plan step 1) and retirement (Plan step 4) new activations keep arriving; the drain path must re-audit to zero immediately before the retirement commit, or the relay must already be the sole drainer — the AC7 evidence is taken at the retirement commit, not at the audit.
- **Publish-then-mark crash window:** a crash between the JetStream publish ack and `MarkProcessed` republishes on the next relay pass; the dedup header (`Nats-Msg-Id`) collapses the duplicate at the stream and `SyncProvider` is idempotent, so the window converges — the relay must never mark before the ack.
- **Drop path stakes:** dropping `provider_activation_outbox` is irreversible and removes the committed-activation record; the recorded decision row must state why dropping beats draining (e.g. zero rows ever produced because the release transaction is NOT PRESENT) — a drop with a non-zero backlog and no per-row accounting is refused.
- **Producer absence:** until TKT-331l lands, no release transaction inserts outbox rows, so the relay/consumer idle; a green suite must not be misread as a live end-to-end activation path.

## Files touched (TKT-331q)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-331q-provider-activated-nats-migration.md | New ticket (this file) | — |
| docs/tickets/README.md | Index row mirrored (draft, P3) | — |
| docs/tickets/TKT-331-adr040-unauthenticated-provider-intake-parent.md | Subticket map gains the 331q row | — |
| docs/sessions/2026-11-10.md | Cut section appended | — |
