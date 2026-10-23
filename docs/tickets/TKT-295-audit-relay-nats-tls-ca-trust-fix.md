<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: audit-relay NATS TLS CA trust fix

- **Type:** bugfix
- **Priority:** P4
- **Tags:** backend, devops, security
- **Status:** open
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** backend-dev (author/cutter, pending)
- **Created:** 2026-10-23
- **Linked sessions:** `docs/sessions/2026-10-23.md`

## Goal

The audit-relay binary can connect to the TLS-enabled NATS server on localhost:4222 by trusting the dev CA, so audit events flow instead of failing TLS verification.

## Background / context

`apps/core/cmd/audit-relay/main.go` previously constructed its NATS client without root CA trust, so the relay could not verify the NATS server's TLS certificate and the connection failed. The fix reads `NATS_TLS_CA` (soft-defaulting to `infrastructure/certs/dev-ca.crt`) and passes `nats.RootCAs` to `NewNATSClient`.

## Scope

- In scope:
  - `apps/core/cmd/audit-relay/main.go` NATS client construction.
  - Env override `NATS_TLS_CA` and default dev CA path.
- Out of scope / non-goals:
  - NATS server TLS provisioning (TKT-041).
  - Production CA distribution.

## Implementation details

- Read env `NATS_TLS_CA`; if unset/empty, default to `infrastructure/certs/dev-ca.crt`.
- Pass `nats.RootCAs` (loaded CA pool) into `NewNATSClient`.

## Plan

1. Implement env read + default in `main.go`.
2. Pass `nats.RootCAs` to `NewNATSClient`.
3. QA gate (owner: testing + QA agents): run scoped suite with coverage and `go vet ./...`; record in `## Audit`.
4. Lead close-out (owner: team lead): verify ACs, record close verdict + SHAs, flip Status.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-23 | Read `NATS_TLS_CA` with soft-default to `infrastructure/certs/dev-ca.crt` and pass `nats.RootCAs` to `NewNATSClient` | The relay must verify the TLS-enabled NATS listener on localhost:4222; trusting the dev CA unblocks local/infra audit flow without hard-coding a path, and the env override keeps production CA injection possible. | Hard-coding only the dev CA path (no override) rejected because it prevents production CA injection; disabling TLS verification rejected because it defeats the trust guarantee. |

## Acceptance criteria

- [ ] AC1: `NATS_TLS_CA` unset → relay loads `infrastructure/certs/dev-ca.crt` and connects to localhost:4222. Pass bar: `go test ./apps/core/cmd/audit-relay/...` exit 0.
- [ ] AC2: `NATS_TLS_CA` set to a valid CA → relay uses it. Pass bar: unit test with env override exit 0.

## Verification

```
go test ./apps/core/cmd/audit-relay/...  → exit 0
go vet ./apps/core/cmd/audit-relay/...  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- Dev CA path assumes repo-relative working dir; production must set `NATS_TLS_CA`.

## Files touched (TKT-295)

- `apps/core/cmd/audit-relay/main.go` — read `NATS_TLS_CA` (default dev CA) and pass `nats.RootCAs` to `NewNATSClient`.