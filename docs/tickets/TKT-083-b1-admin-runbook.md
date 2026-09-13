# Ticket: b1 admin bootstrap runbook

- **Type:** docs
- **Tags:** docs, security
- **Status:** in-progress
- **Responsible agent:** supervisor
- **Created:** 2026-09-13
- **Linked sessions:** `docs/sessions/2026-09-13.md`
- **Linked tickets:** TKT-082 (grant CLI), TKT-052 (RBAC matrix)

## Goal

One operator runbook operators actually follow: from empty database to two active b1 admins, including the localhost-vs-cluster connection gotchas hit live on 2026-09-13.

## Background / context

Requested directly by user ("doc the b1 admin steps for onboarding"). All content already decided/executed today: advisory (platform-wide users, no-password rationale, first-row SQL), TKT-082 (CLI + guards, live-verified 7/7), live debugging (`.svc` DNS only in-cluster, selector-less alias Service → port-forward the Deployment).

## Scope

- In scope: `docs/runbooks/b1-admin-bootstrap.md` + this ticket + index (one commit)
- Out of scope: revoke subcommand, Keycloak path, code changes

## Decision log (reasoning required)

| Date       | Decision                                      | Reasoning                                                                                                                         | Alternatives rejected (and why)                                                |
| ---------- | --------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| 2026-09-13 | New `docs/runbooks/` home (not architecture/) | Operator procedures are read at 2am during incidents; architecture/ is read during design — different readers, different indexing | Appending to operations.md (rejected: buries executable steps in design prose) |

## Acceptance criteria

- [ ] Runbook covers prereqs, root grant (CLI + SQL fallback), second admin, verify queries, revocation, login notes, connection gotchas
- [ ] One commit, doc + ticket + index; not pushed

## Verification

- Commands rerun from the doc where feasible; SHA below
