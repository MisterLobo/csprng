<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Async post-activation embeddings+graph sync — ProviderActivated outbox worker

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database, architecture
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer) (pending); backend-testing (pending); backend-qa (pending); backend-lead (closer) (pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

After the ADR-040 release transaction commits a provider `active` (the final bookable step, D4/D7), a transactional outbox event `ProviderActivated` triggers an async per-provider worker that runs embedding generate+upsert and graph vertex+edge sync for that one provider — skip-and-log on failure, idempotent, retry with dead-letter — and never blocks or rolls back provider registration.

## Background / context

- ADR-040 D4: approval/release is the sole producer of the membership/provider row and the only writer of `providers.status = 'active'` (ADR-038 D6g, cited). ADR-040 D7 Part 3 step 7: the bookable gate is `providers.status == 'active'` (`apps/core/internal/booking/bun_store.go:455`, `Active` at `:474`).
- The release transaction's carrier is NOT PRESENT TODAY (ADR-040 D4: `VerificationWriter` at `apps/core/internal/providerjourney/service.go:71-74` touches only the membership row; the carrier is deferred, owner architect + backend-lead, trigger ADR-038 Deferred item 2). This ticket therefore pins the outbox contract the future release transaction must honour (insert the outbox row in the same transaction as the `active` write) and builds the consumer; it does not build the release transaction.
- Per-provider sync logic already exists in the batch CLI: `syncEmbeddings` (`apps/core/cmd/sync/main.go:303`) and `syncGraph` (`apps/core/cmd/sync/main.go:431`), with graceful degradation (nil embedding generator → skip; unavailable AGE → skip, `checkAgeExtension` at `main.go:526`). TKT-271 owns that batch CLI and states its boundary: "This ticket does NOT modify … the provider registration flow" (`docs/tickets/TKT-271-provider-metadata-sync-cli.md`, Boundary section).
- TKT-106l hands provider-registration wiring to the parent TKT-106 as a named handoff (no implementing child at cut time); TKT-106n owns the ingest side only (`StoreEmbeddings` RPC at `apps/core/internal/server/provider_embeddings_writer.go:35`, exported seam `PersistEmbeddings` at `:110`); `apps/core/internal/authz/tenant_identity_bun.go:150` records embeddings as out of the registration party-row scope.
- No `ProviderActivated` event, provider-activation outbox, or per-provider async worker exists in the tree at cut time: `grep -rn ProviderActivated apps/core --include=*.go` → zero hits (verified by execution at cut). The only transactional-outbox precedent is the audit trail: `AuditLogOutbox` (`apps/core/internal/models/audit_bun.go:40-58`) drained by `apps/core/cmd/audit-relay/main.go`.

## Scope

- In scope:
  - Pinned event + outbox contract: event name `provider.activated`, tenant outbox table `provider_activation_outbox` (Go-first per `docs/architecture/migration-policy.md`), inserted by the release transaction in the same transaction as the `active` write.
  - New per-provider worker package `apps/core/internal/providersync/` with `SyncProvider` (embedding generate+upsert, graph vertex+edge for one provider), and its poller `apps/core/cmd/provider-sync/main.go` modelled on `cmd/audit-relay`.
  - Extraction of the single-provider bodies from `cmd/sync/main.go` (`syncEmbeddings:303`, `syncGraph:431`, `upsertEmbedding:386`) into `providersync.SyncProvider`; `cmd/sync` then calls the extracted function per provider with byte-identical CLI behaviour.
  - Retry / dead-letter rule, registration + readmission idempotency (`UNIQUE(provider_id)`, `ON CONFLICT DO NOTHING`), and the active-only gate (unregistered/rejected/non-active providers never sync).
- Out of scope / non-goals:
  - The release transaction itself (NOT PRESENT; owner architect + backend-lead, trigger ADR-038 Deferred item 2) — this ticket pins its outbox-insert obligation, never implements it.
  - The batch CLI surface (flags, output format, summary) — owned by TKT-271; the extraction must not change it.
  - The embedding ingest RPC / writer seam — owned by TKT-106n (`StoreEmbeddings` / `PersistEmbeddings`); this ticket only calls the seam.
  - Provider-registration party-row wiring — owned by the TKT-106 parent handoff (TKT-106l); `tenant_identity_bun.go:150` keeps embeddings out of that scope.
  - Availability-block sync (`syncAvailability` at `cmd/sync/main.go:555`) — not part of post-activation sync.

### Per-interface boundary table

| Interface | This ticket owns | Owning ticket / lane owns |
| --- | --- | --- |
| Release transaction + `active` write | The outbox-insert obligation pinned as its contract (same transaction) | ADR-040 D4 deferred carrier — architect + backend-lead (trigger: ADR-038 Deferred item 2) |
| `ProviderActivated` event + `provider_activation_outbox` table | Event shape, table model, poller, retry/dead-letter | This ticket (new work; NOT PRESENT at cut) |
| `PersistEmbeddings` / `StoreEmbeddings` (ingest) | Calling the seam once per activated provider | TKT-106n (`provider_embeddings_writer.go:35`, `:110`) |
| Embedding generation `(vector, model_version)` | Calling the generator; skip-and-log when unconfigured | TKT-106l (service boundary) + `EmbeddingGenerator` interface (`cmd/sync/main.go:101-106`, extracted) |
| Graph primitives `CreateGraph` / `EnsureSchema` / `InsertVertex` / `InsertEdge` | Calling them for the one provider | TKT-106d/k (`graph/graph.go:111`, `graph/schema.go:112`, `:179`, `:213`) |
| Batch CLI (`cmd/sync` flags/output) | Nothing — extraction only, behaviour byte-identical | TKT-271 |
| Provider registration party rows | Nothing | TKT-106 parent handoff; `tenant_identity_bun.go:150` |

## Implementation details

Committed verdicts (each carries `file:function` or NOT PRESENT with owner; no invented contracts):

- **Event (this ticket's own contract, NOT PRESENT at cut):** name `provider.activated`; payload JSON `{"provider_id": "<uuid>", "tenant_id": "<tenant-id>"}`; `event_type` column default `'provider.activated'`. Owner: this ticket.
- **Outbox table (NOT PRESENT at cut, owner this ticket):** `tenant_template.provider_activation_outbox`, Bun model in `apps/core/internal/models/provider_activation_outbox.go` registered in `TenantModels()`, generated SQL via `migrate diff` at the next free migration slot (≥ `000047` at cut; highest at cut is `000046_provider_redemption_tokens`), model + SQL + ERD refresh in the same commit per migration policy. Columns (mirroring `AuditLogOutbox`, `models/audit_bun.go:40-58`): `id` uuid PK `default:gen_random_uuid()`; `provider_id` uuid NOT NULL; `tenant_id` text NOT NULL; `event_type` text NOT NULL default `'provider.activated'`; `payload` jsonb NOT NULL; `attempts` int32 NOT NULL default 0; `last_error` text nullzero; `processed` bool NOT NULL default false; `processed_at` timestamptz nullzero; `dead_letter` bool NOT NULL default false; `created_at` timestamptz NOT NULL default now(). `UNIQUE(provider_id)` (idempotency: one activation sync per provider, ever — re-activation is a no-op because the derived stores are already converged and `SyncProvider` is idempotent).
- **Producer obligation (release transaction, NOT PRESENT, owner architect + backend-lead):** the future D4 release transaction inserts exactly one `provider_activation_outbox` row in the SAME transaction as the write of `providers.status = 'active'`, with `ON CONFLICT (provider_id) DO NOTHING`. No other producer may insert the row. A failed release rolls the row back with it — the event can never fire for an uncommitted activation.
- **Worker (NOT PRESENT at cut, owner this ticket):** new package `apps/core/internal/providersync/`:
  - `syncer.go` — `func SyncProvider(ctx context.Context, deps Deps, tenantID string, providerID uuid.UUID) error`. `Deps` carries a DB handle, an `EmbeddingGenerator` (the interface at `cmd/sync/main.go:101-106`, moved into this package by the extraction), the `PersistEmbeddings` seam (`provider_embeddings_writer.go:110`), and the graph primitives listed above. Order inside `SyncProvider`: (1) re-read the provider row; if missing or `status != 'active'`, return the sentinel `ErrProviderNotActive` (caller marks the outbox row processed — skip, no writes); (2) embedding leg — nil generator or generate error → log + skip that leg only; (3) graph leg — `checkAgeExtension` (moved from `cmd/sync/main.go:526`) unavailable → log + skip that leg only; (4) mark the outbox row processed on full or partial (leg-skipped) success; (5) on a leg error other than skip, increment `attempts`, set `last_error`, and return the error to the poller (never to registration — the poller has no registration caller).
  - `poller.go` — `func PollOnce(ctx context.Context, deps Deps) (int, error)`: selects unprocessed, non-dead-letter rows ordered by `created_at`, calls `SyncProvider` per row.
  - `main.go` under `apps/core/cmd/provider-sync/` — poll loop modelled on `apps/core/cmd/audit-relay/main.go` (batch flag, poll interval via env per house rules — no hardcoded service names).
- **Extraction (consumed, exists):** `syncEmbeddings` (`cmd/sync/main.go:303`), `syncGraph` (`:431`), `upsertEmbedding` (`:386`), `fetchProviders` (`:658`), `checkAgeExtension` (`:526`). This ticket moves the per-provider bodies into `SyncProvider`; `cmd/sync` keeps `fetchProviders`, flags, and JSON-lines output, and delegates per provider. Boundary with TKT-271: any CLI-behaviour change is TKT-271's to make, never this ticket's.
- **Retry / dead-letter rule (committed):** `maxAttempts = 3` constant in `providersync`. Each failed `SyncProvider` attempt increments `attempts`; at `attempts >= 3` the poller sets `dead_letter = true`, `processed = true`, `processed_at = now()` and logs once. No exponential backoff in this slice (poll interval is the spacing); tuning it is a follow-up, not an AC.
- **Ingest (consumed, exists):** embedding persistence goes through `PersistEmbeddings` (`provider_embeddings_writer.go:110`), never a second writer. TKT-106n owns that seam; if it changes, this ticket adapts its call site only.
- **Graph (consumed, exists):** vertex via `graph.InsertVertex` (`schema.go:179`, `LabelProvider`, props `provider_id` + `tenant_id`), `BELONGS_TO` edge via `graph.InsertEdge` (`schema.go:213`) only when `providers.org_id` is non-null — the exact per-provider bodies at `cmd/sync/main.go:480-500`. TKT-106d/k own the primitives.

## Plan

1. Add the `ProviderActivationOutbox` Bun model, register it in `TenantModels()`, generate the migration with `migrate diff` (next free slot ≥ `000047`), refresh `docs/architecture/schema-erd.md` — model + SQL + ERD in one commit (migration policy §1).
2. Extract the per-provider bodies from `cmd/sync/main.go` into `apps/core/internal/providersync/syncer.go` (`SyncProvider`); rewire `cmd/sync` to delegate per provider; prove TKT-271's CLI surface is unchanged by the existing `cmd/sync` suite.
3. Add the poller (`poller.go` + `cmd/provider-sync/main.go`) on the `cmd/audit-relay` pattern: `PollOnce`, attempt counting, dead-letter at 3 attempts, skip-and-log so a failure never reaches registration.
4. Add hermetic tests in `internal/providersync` with fake deps (no infra): active happy path, idempotent re-run, non-active skip, embedding-failure leg skip, dead-letter at 3 attempts, duplicate outbox insert. No test requires the pgtest venue; venue probes are out of scope for this slice.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./internal/providersync/... ./cmd/sync/... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-11-09 | Cut as TKT-332 (next free number; TKT-331 family max at HEAD) | Uniqueness gate requires one non-lettered file per numeric ID; `ls docs/tickets` at cut showed 331f as the highest lettered child of 331, so 332 is free | Lettered child of 331 (rejected: this is not a phase/scope slice of the ADR-040 intake ticket — the release carrier itself is deferred outside 331, and this consumer is a separate lane with its own close bar) |
| 2026-11-09 | Outbox table modelled on `AuditLogOutbox` (tenant-scoped, `UNIQUE(provider_id)`), not a public table or NATS publish from the release transaction | Providers are tenant rows, so the activation fact is tenant-scoped; the audit precedent (`models/audit_bun.go:40`) already solves the dual-write problem on this stack, and poller + `UNIQUE(provider_id)` gives registration/readmission idempotency mechanically | Publishing to NATS inside the release transaction (rejected: reintroduces the dual-write the outbox exists to kill; a publish failure after commit would silently lose the sync); public outbox table (rejected: leaks a tenant-scoped fact into the public schema) |
| 2026-11-09 | Worker consumes `PersistEmbeddings` (TKT-106n seam) rather than reusing `upsertEmbedding` directly | One writer per store prevents the two paths drifting (the exact drift `upsertEmbedding`'s own comment at `cmd/sync/main.go:386-395` warns about); the seam exists at `provider_embeddings_writer.go:110` | Duplicating the UPDATE-then-INSERT in the worker (rejected: second writer, silent drift when 106n changes quantization or staleness rules) |
| 2026-11-09 | Dead-letter at 3 attempts, no backoff in this slice | A bounded, countable rule is mechanically testable (AC6); backoff tuning needs production timings this ticket cannot measure | Unbounded retry (rejected: a poison provider syncs forever and pollutes the outbox); backoff now (rejected: unmeasurable constants invented at cut time) |
| 2026-11-09 | `UNIQUE(provider_id)` suppresses re-activation events | Derived stores are convergent and `SyncProvider` is idempotent, so a second activation needs no second sync; the constraint makes duplicate delivery a no-op at insert time | `UNIQUE(provider_id, created_at)` or no constraint (rejected: retry storms and double-registration would each queue a redundant sync; idempotency must hold at the row, not just in the worker) |

## Acceptance criteria

- [ ] **AC1** — the outbox model exists and is registered. Pass bar: `rg -c 'ProviderActivationOutbox' apps/core/internal/models/provider_activation_outbox.go apps/core/internal/models/tenant.go` → ≥ 2 (cwd repo root, exit 0), AND `rg -c 'provider_activation_outbox' apps/core/internal/models/tenant.go` → ≥ 1.
- [ ] **AC2** — the generated migration for the outbox table exists with a WHY comment. Pass bar: `rg -l 'provider_activation_outbox' apps/core/migrations/*.up.sql` → exactly one file (exit 0), AND `rg -c 'WHY' <that file>` → ≥ 1.
- [ ] **AC3** — an active provider syncs embedding + graph through the worker. Pass bar: `rg -c 'func TestSyncProviderActiveSyncsBothLegs' apps/core/internal/providersync/` → ≥ 1, AND `go test ./internal/providersync/ -run TestSyncProviderActiveSyncsBothLegs -v -count=1` → exit 0 with exactly 1 `--- PASS` line (cwd `apps/core`).
- [ ] **AC4** — a second run for the same provider is a no-op (idempotent). Pass bar: `rg -c 'func TestSyncProviderRerunIsIdempotent' apps/core/internal/providersync/` → ≥ 1, AND `go test ./internal/providersync/ -run TestSyncProviderRerunIsIdempotent -v -count=1` → exit 0 with exactly 1 `--- PASS` line.
- [ ] **AC5** — a non-active or missing provider never syncs. Pass bar: `rg -c 'func TestSyncProviderSkipsNonActive' apps/core/internal/providersync/` → ≥ 1, AND `go test ./internal/providersync/ -run TestSyncProviderSkipsNonActive -v -count=1` → exit 0 with exactly 1 `--- PASS` line.
- [ ] **AC6** — an embedding-generator failure skips that leg and still runs the graph leg. Pass bar: `rg -c 'func TestSyncProviderEmbeddingFailureStillSyncsGraph' apps/core/internal/providersync/` → ≥ 1, AND `go test ./internal/providersync/ -run TestSyncProviderEmbeddingFailureStillSyncsGraph -v -count=1` → exit 0 with exactly 1 `--- PASS` line.
- [ ] **AC7** — a row failing 3 attempts is dead-lettered and no longer polled. Pass bar: `rg -c 'func TestPollOnceDeadLettersAfterThreeAttempts' apps/core/internal/providersync/` → ≥ 1, AND `go test ./internal/providersync/ -run TestPollOnceDeadLettersAfterThreeAttempts -v -count=1` → exit 0 with exactly 1 `--- PASS` line.
- [ ] **AC8** — duplicate outbox inserts for one provider collapse to one row. Pass bar: `rg -c 'func TestOutboxInsertIsIdempotentPerProvider' apps/core/internal/providersync/` → ≥ 1, AND `go test ./internal/providersync/ -run TestOutboxInsertIsIdempotentPerProvider -v -count=1` → exit 0 with exactly 1 `--- PASS` line.
- [ ] **AC9** — the batch CLI surface is unchanged by the extraction. Pass bar: `go test ./cmd/sync/... -count=1` → exit 0 (cwd `apps/core`).
- [ ] **AC10** — static gate is clean. Pass bar: `go vet ./...` → exit 0 (cwd `apps/core`).

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
go test ./internal/providersync/ -v -count=1  → <exit 0, PASS count per AC>
go test ./cmd/sync/... -count=1  → <exit 0>
go vet ./...  → <exit 0>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| --- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut (draft, no code) | Next free number 332 verified by `ls docs/tickets`; anchors verified by grep; no AC ticked, no promotion |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-332)

| File | Change | Commit |
| --- | ------ | ------ |
| `docs/tickets/TKT-332-async-post-activation-sync.md` | New draft ticket (this file) | pending (draft cut commit) |
| `docs/tickets/README.md` | Index row mirrored (draft, P3) | pending (draft cut commit) |
| `docs/sessions/2026-11-09.md` | Cut section appended | pending (draft cut commit) |
| `apps/core/internal/models/provider_activation_outbox.go` | New outbox Bun model (planned) | pending |
| `apps/core/internal/models/tenant.go` | `TenantModels()` registration (planned) | pending |
| `apps/core/migrations/NNNNNN_provider_activation_outbox.up.sql` / `.down.sql` | Generated SQL, next free slot ≥ 000047 (planned) | pending |
| `apps/core/internal/providersync/syncer.go` | `SyncProvider` + `Deps` (planned) | pending |
| `apps/core/internal/providersync/poller.go` | `PollOnce`, retry/dead-letter (planned) | pending |
| `apps/core/cmd/provider-sync/main.go` | Poller binary (planned) | pending |
| `apps/core/cmd/sync/main.go` | Delegate per provider to extracted `SyncProvider` (planned; CLI surface unchanged) | pending |
| `docs/architecture/schema-erd.md` | ERD refresh for the new table (planned) | pending |

## Risks / open questions

- The release transaction does not exist yet (ADR-040 D4 deferred) — this ticket's producer obligation is a contract on a future lane; the worker must be testable without it (AC3–AC8 drive the outbox row directly, never the release transaction).
- TKT-271 is `open` and owns `cmd/sync`: the extraction touches the same file, so the two lanes must sequence (extraction first, CLI behaviour after) or accept an irreconcilable-interleave escalation — never a revert of the other lane's hunks.
- Migration slot race: `000047` is next free at cut, but the TKT-331 family is still landing; the implementer re-verifies the slot at implementation time and takes the next free number.
- No backoff in the retry rule: a persistently failing provider is dead-lettered after 3 attempts and needs a manual/operator requeue (documented follow-up, not an AC).
