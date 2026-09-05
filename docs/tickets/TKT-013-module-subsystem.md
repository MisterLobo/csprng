# Ticket: Module subsystem for cross-runtime capabilities

- **Type:** feature
- **Tags:** architecture, backend, devops
- **Status:** draft
- **Responsible agent:** supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Design a universal module subsystem so that capabilities shared across runtimes (tenant context, auth, logging, telemetry, crypto, config) are implemented once and consumed by all five runtimes: gateway, core, signal, ai, ops. Each runtime must be able to import and use these modules without embedding or duplicating code.

## Background / context

The platform has five runtimes:

- **gateway** (NestJS/TypeScript) — API gateway, routing, auth
- **core** (Go + Fiber) — domain logic, data, payments
- **signal** (Rust) — graph/relation, opaque queries
- **ai** (Python) — embeddings, ranking
- **ops** (.NET 10) — platform ops tooling

Several concerns are universal — they appear in every runtime:

- Tenant context propagation (tenant_id always present)
- Observability (logging, metrics, traces)
- Configuration loading
- Crypto operations (hashing, HMAC, envelope operations)
- Auth token validation

Currently each runtime re-implements or hard-codes these. A shared module subsystem solves duplication and ensures consistent behavior.

## Scope

### In scope:

- [ ] Design universal capability interface (contract per capability)
- [ ] Determine implementation language per capability (some may be multi-language)
- [ ] Determine distribution mechanism (which as lib import, which as sidecar service)
- [ ] Write `docs/architecture/module-subsystem.md`
- [ ] Decision log with reasoning

### Out of scope / non-goals:

- [ ] Implementation code (future tickets per module)
- [ ] Service-to-service communication (NATS) — separate design
- [ ] Data storage schema — lives in domain docs

## Plan

1. Identify all shared capabilities across runtimes
2. Classify each as: (a) library import, (b) sidecar service, (c) both
3. Design interface contract per capability
4. Document distribution mechanism
5. Write `docs/architecture/module-subsystem.md`

## Decision log

| Date       | Decision | Reasoning | Alternatives rejected |
| ---------- | -------- | --------- | --------------------- |
| 2026-09-06 | ...      | ...       | ...                   |

## Acceptance criteria

- [ ] `docs/architecture/module-subsystem.md` exists
- [ ] All capabilities classified (lib / sidecar / both)
- [ ] Each capability has an interface contract description
- [ ] Distribution mechanism defined per capability
- [ ] Cross-runtime conflicts addressed (e.g., Go and Rust both need HMAC)

## Risks / open questions

- How to handle capability version skew across runtimes
- Whether sidecar adds latency vs library adds coupling
