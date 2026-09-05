# Feature: Reliable, resilient, durable architecture doc

- **Type:** docs
- **Tags:** architecture, backend, devops
- **Status:** in-progress
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Create `docs/architecture/reliable-resilient-durable.md` — a single reference doc covering:

1. **Reliability** — SLAs, error budgets, graceful degradation
2. **Resilience** — circuit breakers, retries, timeouts, bulkheads
3. **Durability** — data durability guarantees, WAL, replication, backups
4. **Idempotency** — preventing duplicate operations across all APIs and workflows

## Background / context

The platform has multiple runtimes (core, signal, ops, gateway, consumer-api) running in Kubernetes. Each layer needs explicit reliability patterns. This doc synthesizes patterns from existing ADRs (ADR-002 Temporal, ADR-003 data layer, ADR-005 HTTP+gRPC) into a coherent picture.

## Scope

- Reliability: SLA targets per runtime, error budget, degradation paths
- Resilience: per-runtime patterns (circuit breakers, retries, timeouts, bulkheads)
- Durability: Percona WAL, Percona cluster HA, backup strategy, RTO/RPO
- Idempotency: duplicate request prevention, idempotency keys, at-least-once delivery handling
- Failure modes: what breaks, what recovers, what doesn't

## Plan

1. Research: examine existing docs (ADR-002, ADR-003, ADR-005, operations.md, security.md)
2. Write: architecture doc covering all three areas
3. Review: consistency check against existing docs
4. Commit

## Acceptance criteria

- [ ] Doc exists with Reliability section (SLAs, error budgets)
- [ ] Doc exists with Resilience section (circuit breakers, retries, timeouts)
- [ ] Doc exists with Durability section (WAL, replication, backups, RTO/RPO)
- [ ] Doc exists with Idempotency section (idempotency keys, duplicate detection)
- [ ] No contradiction with existing ADRs
- [ ] Committed

## Verification

```bash
cd docs/architecture && ls reliable-resilient-durable.md
```
