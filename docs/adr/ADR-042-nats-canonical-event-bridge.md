# ADR-042: NATS as the canonical tenant-local event/async bridge

- **Status:** draft
- **Tags:** architecture, backend, security
- **Date:** 2026-11-10
- **Linked ticket:** `docs/tickets/TKT-331q-provider-activated-nats-migration.md` (this ADR must be `accepted` before that ticket implements it)
- **Author:** architect · **Reviewers:** security, architect, backend-lead — the tags name them; the author may not be the sole reviewer

<!-- ADR STRUCTURE (user directive 2026-10-02, binding on new ADRs):
  - PURPOSE and AUDIENCE are required in every ADR and may not be omitted
    or merged into Context. Purpose answers "what problem does this settle
    and why now"; Audience names each agent that acts on this ADR and what
    it owns here. An ADR whose audience cannot be named has no owner and
    does not go to review.
  - The spine is Context → Decision → Alternatives rejected → Consequences
    → References, plus Deferred when something was consciously postponed
    (with owner + what it blocks).
  - Review loop: submit to the reviewers above, address every requested
    change immediately, resubmit until ACCEPT, then promote Status to
    `reviewed` with dated verdicts in the Review record, then prompt the
    user for acceptance. No agent sets `accepted`.
  - REVIEW RUBRIC (user directive 2026-10-22): the six criteria, the house
    scale with the `B−` floor, the one-half-per-reviewer rule, the hard
    10-round cap and the class ledger live in `docs/adr/README.md` ->
    "The review rubric and the round cap". THIS TEMPLATE carries its slots:
    `## Review rubric` (the per-criterion grade and the overall grade), the
    Review record (the grade and half in the verdict cell, the class token
    in the disposition cell), and `## Review rubric and round ledger` (only
    past the cap).
  - Decision logs are append-only (see the block at the end).
-->

## Purpose

Settle, once, how tenant-local async work gets from a committed database transaction to a handler — because the repo now has two live patterns competing for that job. TKT-331g (done, `f8fe7b85`) built a per-tenant outbox table plus a polling worker (`PollOnce` + `cmd/provider-sync`) for `provider.activated`; TKT-331q then migrates that exact event to NATS JetStream and retires the poller. Without this ADR every new tenant-local event re-litigates the same choice, and every new per-tenant outbox table re-buys the `EnsureTenantSchema` backfill scaling cost TKT-331q records. This ADR makes NATS JetStream the canonical bridge for future tenant-local events, and confines durable outbox tables to the one place they are still the right tool: the `public` schema, where needed.

## Audience

- **architect:** owns this ADR — the bridge decision, the supersession scope, and the tenant-vs-public boundary it draws.
- **security:** reviews the tenant-isolation and exposure half — subject discipline, payload contents, and every rule's failure mode.
- **backend-lead:** owns buildability for the owning team — the publisher/consumer shape in the existing Core service, and the TKT-331q migration it gates.
- **backend-dev:** implements bound tickets against the Decision below; never invents a new outbox schema or stream shape outside it.

## Context

The state before the decision, with evidence a reader can check at HEAD on 2026-11-10:

- **ADR-009 (accepted)** pins the transactional outbox pattern: business data + outbox record in one Percona transaction, a relay polls the `outbox` table and publishes to NATS, `Nats-Msg-Id` dedup (`docs/adr/ADR-009-outbox-pattern.md:13-42`). Its schema is a bare, unqualified global `outbox` with no `tenant_id` (`docs/adr/ADR-009-outbox-pattern.md:22-33`) — a shape the tenancy model has since moved past for tenant-scoped facts.
- **The audit pipeline is the durable-delivery precedent.** JetStream stream config + idempotent `EnsureStream` (`apps/core/internal/audit/relay/stream.go:23-65`, `StreamName = "AUDIT"` at `:11`), the testable `NATSClient` seam (`apps/core/internal/audit/relay/nats.go:11-23`), durable consumer config with explicit ack and `MaxDeliver: 3` (`apps/core/internal/audit/relay/stream.go:69-79`), tenant-scoped subjects `audit.<slug>.<event_type>` (`apps/core/internal/audit/relay/nats.go:114-122`), and Core config `NATSURL` (`apps/core/internal/config/config.go:56`).
- **The audit outbox is the standing example of the public-schema exception.** `PlatformAuditLogOutbox` is registered in `PublicModels()` (`apps/core/internal/models/public.go:107-108`) and drained by `PlatformRelay` publishing per row (`apps/core/internal/audit/relay/platform_relay.go:14-27`), with subjects `audit.platform.<event_type>` (`apps/core/internal/audit/relay/nats.go:97-112`). The older per-tenant `AuditLogOutbox` also remains registered in `TenantModels()` (`apps/core/internal/models/tenant.go:382-383`). Neither is created by this ADR; both stay as the landed audit precedent.
- **TKT-331g (`done`, `f8fe7b85`) built the tenant-outbox donor for `provider.activated`:** `ProviderActivationOutbox` (`apps/core/internal/models/provider_activation_outbox.go`, `UNIQUE(provider_id)`, `event_type` default `'provider.activated'`), `providersync.SyncProvider`, `PollOnce` (`apps/core/internal/providersync/poller.go`), and `cmd/provider-sync` (Deployment in `infrastructure/kustomize/base/core.yaml`). It worked — venue-drained end to end — and it is the pattern this ADR supersedes **for future events**, not the implementation it rewrites.
- **TKT-331q (draft, `docs/tickets/TKT-331q-provider-activated-nats-migration.md`) is the first consumer of this decision:** JetStream durable delivery of `provider.activated` on a `PROVIDER` stream, subject `provider.<tenant-slug>.provider.activated`, `Nats-Msg-Id: provider.activated:<provider_id>`, a durable consumer goroutine in the existing Core service reusing `SyncProvider` (no separate Deployment), and retirement of `cmd/provider-sync` + `PollOnce` only after the drain-or-drop gate. Its recorded scaling win is the forcing function for the "no new tenant-template outbox" rule: every new `tenant_template` table must be materialized on every existing tenant via `EnsureTenantSchema`, so per-tenant outbox cost grows with tenant count on every tenant creation and backfill (TKT-331q Decision log, 2026-11-10).
- **The producer absence is known and out of scope here:** the ADR-040 D4 release transaction that would insert committed activations is NOT PRESENT (owner architect + backend-lead, tracked by TKT-331l). This ADR decides delivery, not production.

## Decision

**NATS JetStream is the canonical event/async bridge for tenant-local async events.** A tenant-local event is delivered by publishing after the producing transaction commits, to a per-domain JetStream stream, under tenant publish discipline; a handler consumes it as a goroutine in the service that already owns the handler logic. No new per-tenant (tenant-template) outbox tables are created for future tenant-local events.

Numbered sub-decisions, each with its reasoning:

- **D1 — Tenant-local events travel by NATS, not by a new tenant outbox table.** Reasoning: the stream carries the event in stream retention, not in a per-tenant Postgres table, so delivery scales with stream retention rather than with tenant count — removing the `EnsureTenantSchema` backfill obligation that TKT-331g's table imposed on every tenant (TKT-331q Decision log, 2026-11-10). The audit pipeline already proves this shape on this stack (Context above).
- **D2 — Publish-after-commit, never publish-inside-the-transaction.** The publisher publishes only for rows/state the transaction committed, and marks any durable record (where one exists, D4) only after the JetStream `PubAck`. Reasoning: publishing inside the transaction reintroduces the dual-write the outbox pattern exists to kill — a publish failure after commit would silently lose the event (TKT-331g Decision log, 2026-11-09). The crash window between publish ack and mark-processed converges: the `Nats-Msg-Id` dedup header collapses the republish at the stream and handlers are idempotent (TKT-331q Risks, 2026-11-10).
- **D3 — Handlers are goroutines in the existing owning service, not new Deployments.** Publisher relay and durable consumer start from the existing service lifecycle (Core: `server.go` `RunWithDeps`), read `config.NATSURL` (`apps/core/internal/config/config.go:56`), and drain on context cancellation. Reasoning: the handler needs the owning service's seams (`SyncProvider`, `TenantDBOpener`, config) — all already in that process; a second binary duplicates the poller topology this decision retires and adds a second deployable for one consumer (TKT-331q Decision log, 2026-11-10).
- **D4 — The durable outbox survives only in the `public` schema, only where needed.** Where an event genuinely requires a durable, replayable record (the audit pipeline is the standing example), the outbox is a single global table in `public` (registered in `PublicModels()`, e.g. `apps/core/internal/models/public.go:99-108`), drained by a relay on the `PlatformRelay` shape (`apps/core/internal/audit/relay/platform_relay.go:14-27`). Reasoning: a public-schema fact has no per-tenant materialization cost, so durability there does not buy the scaling defect D1 removes; and a platform/cross-tenant lifecycle event (before any tenant schema exists) cannot live in a tenant schema at all (`apps/core/internal/audit/relay/nats.go:97-102`). This ADR creates no new public outbox; it names the only place one may be created.
- **D5 — Every bridge carries the audit-proven delivery contracts.** Per-domain stream ensured idempotently at startup (`EnsureStream` shape, `apps/core/internal/audit/relay/stream.go:43-65`); tenant publish discipline — subject `<domain>.<tenant-slug>.<event_type>`, slug derived from the committed row's tenant context, never a caller-supplied slug (`SubjectFor` shape, `apps/core/internal/audit/relay/nats.go:114-122`); dedup header `Nats-Msg-Id: <event_type>:<aggregate_id>`; explicit ack only after the handler returns, `MaxDeliver: 3`, dead-letter-with-log at the third delivery, never acked silently (consumer shape, `apps/core/internal/audit/relay/stream.go:69-79`); handlers idempotent and fail-closed (a handler that cannot verify its preconditions acks with no retry rather than syncing — the TKT-331g active-only gate). Reasoning: these are the contracts TKT-331g proved under the poller (`UNIQUE(provider_id)`, dead-letter at 3, skip-and-log, active-only); NATS delivery must preserve them, not silently weaken them (TKT-331q Implementation details, 2026-11-10).
- **D6 — Scope of supersession, stated narrowly.** This ADR supersedes **ADR-009's per-event tenant-outbox polling as the default for future tenant-local events** and **TKT-331g's poller + tenant-outbox shape for future events**. It does **not** supersede ADR-009 wholesale, does not touch the landed audit outboxes (D4), and does not rewrite TKT-331g's landed `provider_activation_outbox` — that table's fate is decided by TKT-331q's drain-or-drop gate (drain via `PollOnce` to zero, or a single migration-policy drop commit after NATS is live), never by this ADR. Reasoning: "supersedes ADR-009" unscoped would void the pattern the audit pipeline still uses; the retirement this ADR wants is of the *default*, not of the *record*.

### Recommendation note — new-stream retention and size values

**Recommended value:** mirror `StreamConfig` at `apps/core/internal/audit/relay/stream.go:23-39` per new domain stream — file storage, `LimitsPolicy`, `MaxAge` 7 days, `MaxBytes` 5GB, `MaxMsgSize` 8MB, `Duplicates: 2 * time.Minute`.

**Reasoning:** every value follows mechanically from the landed audit stream; TKT-331q already commits exactly these for the `PROVIDER` stream.

**Explicit flag:** This is a recommendation, not a pinned value. Inferring it as fact would violate the "never invent a construction" rule (ADR-026:45). A formal pin + security review + user sign-off is required before these values are in force for any stream beyond the `PROVIDER` stream TKT-331q pins.

### Recommendation note — consumer ack timing values

**Recommended value:** mirror `ConsumerConfig` at `apps/core/internal/audit/relay/stream.go:69-79` — `AckExplicitPolicy`, `MaxDeliver: 3`, `AckWait: 30s`, `DeliverAllPolicy`.

**Reasoning:** these are the landed audit consumer values and the values TKT-331q commits for `provider-activated-core`; no tenant-local event has yet required different timing.

**Explicit flag:** This is a recommendation, not a pinned value. Inferring it as fact would violate the "never invent a construction" rule (ADR-026:45). A formal pin + security review + user sign-off is required before these values are in force as a general rule.

## Alternatives rejected

- **Per-tenant outbox polling as the standing default (the TKT-331g shape, generalized).** Rejected: it works — TKT-331g venue-drained — but every new tenant-local event would add another `tenant_template` table and another `EnsureTenantSchema` backfill obligation, so total schema cost grows with tenant count forever (TKT-331q Decision log, 2026-11-10). D1/D6 retire it as the default; existing instances drain or drop under their own tickets.
- **Direct DB triggers (`LISTEN/NOTIFY`, trigger-on-commit) as the bridge.** Rejected: triggers couple delivery to the database session and connection lifecycle, give no stream retention, no consumer-group ack/dedup semantics, and no testable seam equivalent to `NATSClient` (`apps/core/internal/audit/relay/nats.go:11-23`); a trigger that fires before commit reintroduces the dual-write D2 forbids, and one that cannot fire after commit loses the event silently. No in-repo precedent exists for trigger-based delivery.
- **Publish inside the producing transaction (dual-write).** Rejected: a publish failure after commit loses the event with no record of the loss — the exact failure the transactional outbox exists to prevent (TKT-331g Decision log, 2026-11-09; ADR-009 Consequences). D2's publish-after-commit is the minimum atomicity the bridge may offer.
- **A separate Deployment/binary per handler.** Rejected: the handler needs the owning service's seams and config; a second binary duplicates the retired poller topology and adds a second deployable for one goroutine (TKT-331q Decision log, 2026-11-10). D3 keeps handlers in-process.
- **A single shared stream for all domains (widening `AUDIT`).** Rejected: one domain's retention, size, and consumer policy would become every domain's; a poison domain could pressure the audit stream's 5GB cap (`apps/core/internal/audit/relay/stream.go:33-34`). Per-domain streams, each ensured idempotently (D5), keep blast radius per domain. TKT-331q commits a separate `PROVIDER` stream for exactly this reason.
- **CDC (Debezium) / 2PC.** Rejected: ADR-009 already rejected both (operational complexity + a Kafka dependency; 2PC not supported by NATS and latency-adding) (`docs/adr/ADR-009-outbox-pattern.md:74-79`), and nothing in the record since reopens them.

## Consequences

- **What becomes true:** a new tenant-local async event is delivered by a per-domain JetStream stream + a consumer goroutine in the owning service, under the D5 contracts; no new `tenant_template` outbox table is created for it, so the `EnsureTenantSchema` backfill does not grow with the event count. Reading `TenantModels()` and the migration chain, an implementer can see that no new tenant outbox has been added as the default.
- **What becomes harder / cost accepted:** publish-after-commit trades ADR-009's "DB commit + event always paired" atomicity for a bounded crash window (publish ack → mark): a crash there republishes, and convergence depends on `Nats-Msg-Id` dedup plus idempotent handlers (D2). Stream retention (7 days, recommended) replaces the outbox table as the replay horizon — an event older than retention is gone unless a durable record (D4) captured it. NATS/JetStream becomes a load-bearing dependency for tenant-local async paths; its outage delays delivery rather than losing it (relay/consumer retry), but consumers must handle redelivery, not assume exactly-once.
- **What someone else must now do:** TKT-331q implements the first instance (accepted-ADR gate: this ADR must be `accepted` before TKT-331q implements it); future event tickets name their stream, subject, dedup header, and durable consumer in their Implementation details and never propose a tenant-template outbox table without superseding this ADR. The `provider_activation_outbox` drop, if chosen, lands in one migration-policy commit (model removal + generated down migration + ERD refresh) under TKT-331q's gate — this ADR never drops it directly.
- **Enforcement surfaces:** the migration-policy chain (Go-first model → `PublicModels()`/`TenantModels()` registration → `migrate diff` same commit) is the mechanical gate that makes D4 checkable — a new public global outbox must appear in `PublicModels()` (`apps/core/internal/models/public.go:99-108`) in the same commit as its model; the TKT-331q AC bars (stream-config grep, publish-subject/dedup test, durable-ack test, no-`provider-sync`-workload render) are the first instance's executable carriers. No new gate is created by this ADR.
- **Trust assumptions:** tenant publish discipline trusts the publisher to derive the slug from committed tenant context (never caller input); consumers trust `tenant_id` in the payload only after re-reading the tenant row through the owning service's gate (the active-only re-read pattern), never as an authorization fact on its own. NATS transport security (TLS/auth) is infrastructure configuration, not decided here.

## Deferred

| item | owner | what it blocks | trigger to revisit |
| ---- | ----- | -------------- | ------------------ |
| Formal pin of the recommended stream retention/size values and consumer ack timing (Recommendation notes above) for streams beyond TKT-331q's `PROVIDER` stream | architect (draft pin); security (review) | Generalizing D5's values into a binding rule for every future domain stream | The second tenant-local event ticket that needs its own stream — pin at that cut, not before |
| Replay/requeue tooling for dead-lettered messages (operator requeue after the 3-delivery dead-letter) | backend-lead | Operators recovering poison messages without code changes | First production dead-letter, or the first event whose handler needs manual requeue |
| Cross-domain / cross-tenant event taxonomy (which events are tenant-local vs platform, and the `audit.platform.`-style subject for the latter) | architect | A second platform-scope event beyond the audit lifecycle events | A ticket proposing a cross-tenant event that is not audit |

## References

- [docs/adr/ADR-009-outbox-pattern.md](ADR-009-outbox-pattern.md) — the transactional outbox pattern this ADR narrows for future tenant-local events (accepted).
- [apps/core/internal/audit/relay/stream.go](../../apps/core/internal/audit/relay/stream.go) — `EnsureStream` + `ConsumerConfig`, the delivery-contract precedent (D5).
- [apps/core/internal/audit/relay/nats.go](../../apps/core/internal/audit/relay/nats.go) — `NATSClient` seam, `SubjectFor`, `PlatformSubjectFor` (D4/D5).
- [apps/core/internal/audit/relay/platform_relay.go](../../apps/core/internal/audit/relay/platform_relay.go) — `PlatformRelay` over the public outbox, the standing D4 example.
- [apps/core/internal/models/public.go](../../apps/core/internal/models/public.go) — `PublicModels()` registration the D4 mechanical gate checks.
- [docs/tickets/TKT-331g-async-post-activation-sync.md](../tickets/TKT-331g-async-post-activation-sync.md) — the done donor (`f8fe7b85`); superseded for future events (D6).
- [docs/tickets/TKT-331q-provider-activated-nats-migration.md](../tickets/TKT-331q-provider-activated-nats-migration.md) — the first bound implementation; gated on this ADR's acceptance.

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades the ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades **its own domain's half** and names that half; the overall grade is the **lowest** half grade.

One row per criterion the reviewer graded. **A bare letter with no finding is not a grade** — the third column is the evidence that sets it, and the reviewer audits its own grade.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context | <A+..F> | <the tree-state reason that is cited, or the one that is re-derived> |
| B — Goal | <A+..F> | <how the decision is stated, or what is implicit> |
| C — Substance | <A+..F> | <the rule that is unreachable or inexpressible, or why none is> |
| D — Alternatives | <A+..F> | <the rejection with no reason, or why each has one> |
| E — Deferred | <A+..F> | <the open item with no owner or trigger, or why each has one> |
| F — Exposure | <A+..F> | <the rule that fails open, or why each fails closed> |

**Halves and the overall grade:** <reviewer> — <half> — <grade>; <reviewer> — <half> — <grade>. **Overall: <grade>** (the lowest half grade; the floor is `B−`).

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-10 | architect (author) | Draft cut submitted — review loop started, no verdict yet | DESIGN ×0 — submitted to security, architect, backend-lead per Tags/Audience; Status stays `draft` until ACCEPT rows land |

Append one row per review round. `Status: reviewed` requires an ACCEPT row here.

**The verdict cell carries the grade and the half**, and **the disposition cell BEGINS with the round's class token** (`DESIGN` / `REACH` / `EXPRESS` / `PROPAGATE` / `MECHANIC` / `STALE`, with its count) so the ledger is machine-readable and the loop can see why it is long. A round dominated by `PROPAGATE`/`MECHANIC`/`STALE` means the propagation is manual: build the check that would have caught it, run it, then resubmit.

**The round cap is 10, and it is hard.** An ADR that has not reached ACCEPT within 10 rounds does not get another round and is not promoted — the author records the ledger below and escalates to the user.

## Decision log (append-only)

Record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row naming what it replaces.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Cut ADR-042 as `draft`, owner architect, reviewers security + architect + backend-lead; Linked ticket TKT-331q | The brief's record (TKT-331g `f8fe7b85` superseded for future events; TKT-331q as the provider-activation NATS follow-up under TKT-331; AuditRelay precedent) needs one canonical ruling before TKT-331q implements, and the ADR index's next free number at HEAD is 042 (`ls docs/adr/` verified) | Cutting under ADR-009 as an amendment — rejected: ADR-009 is `accepted`/byte-frozen and this decision narrows its default, which is a new ADR's job, not an in-place edit |
| 2026-11-10 | Supersession scoped to ADR-009's tenant-outbox-polling default + TKT-331g's shape for future events (D6); audit outboxes and `provider_activation_outbox` untouched by this ADR | "Supersedes ADR-009" unscoped would void the pattern the audit pipeline still uses (ADR-024, accepted); the landed `provider_activation_outbox` table's fate belongs to TKT-331q's drain-or-drop gate, not to this ADR | Superseding ADR-009 wholesale — rejected: overstates the retirement and strands the audit precedent. Dropping `provider_activation_outbox` here — rejected: a drop without TKT-331q's backlog audit is exactly the silent strand the gate exists to refuse |
| 2026-11-10 | Stream retention/size and consumer ack timing recorded as Recommendation notes, not pins (per ADR-026:45) | Both follow mechanically from `audit/relay/stream.go` and are already committed for `PROVIDER` by TKT-331q, so the natural inference is recorded without inventing a construction; a formal pin needs security review + user sign-off | Pinning them in this draft — rejected: the author cannot pin values unilaterally. Leaving them blank — rejected: a silent gap on values every future stream will copy |
