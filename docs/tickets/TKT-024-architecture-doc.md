# Feature: Document overall architectural design

- **Type:** docs
- **Tags:** architecture, docs
- **Status:** in-progress
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Create `docs/architecture/architecture.md` — a single doc that captures the overall architectural design of the platform: modular monolith, communication patterns, data ownership, and how the pieces fit together.

## Background / context

The platform has 6 ADRs covering individual decisions (E2EE, Temporal, Percona, gRPC, observability, booking, payments, outbox, object storage). There is no single doc that shows how everything fits together. This doc fills that gap.

## Scope

- Modular monolith architecture (domain-isolated runtimes sharing one DB)
- Communication patterns (gRPC, HTTP, NATS, Temporal)
- Data ownership (who owns what data)
- Saga orchestration (Temporal workflows vs async messaging)
- Outbox pattern (atomic DB + event publishing)
- CQRS position (not adopted, but blind-index read optimization)
- Deployment view (k3d local, k8s prod)

## Plan

1. Write `docs/architecture/architecture.md`
2. Link to ADRs for details (don't restate)
3. Commit

## Acceptance criteria

- [ ] Doc exists
- [ ] Covers modular monolith with domain runtimes
- [ ] Covers communication patterns (gRPC, HTTP, NATS, Temporal)
- [ ] Covers data ownership (Percona as single source of truth)
- [ ] Links to relevant ADRs
- [ ] Committed
