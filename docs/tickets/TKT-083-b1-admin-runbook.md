# Ticket: b1 admin bootstrap runbook

- **Type:** docs
- **Tags:** docs, security
- **Status:** done
- **Responsible agent:** supervisor
- **Created:** 2026-09-13
- **Linked sessions:** `docs/sessions/2026-09-13.md` (base64 fix + TKT-082 live verification), `docs/sessions/2026-09-14.md` (executor wiring + session entry)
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

- [x] Runbook covers prereqs, root grant (CLI + SQL fallback), second admin, verify queries, revocation, login notes, connection gotchas
- [x] One commit (`2fa0348`), doc + ticket + index (`docs/tickets/README.md`); session entries (`docs/sessions/2026-09-13.md` + `docs/sessions/2026-09-14.md`); not pushed

## Verification

- Commit: `2fa0348` (`docs: b1 admin bootstrap runbook (TKT-083)`)
- Files: `docs/runbooks/b1-admin-bootstrap.md` (226 lines, 7 steps, 5 gotchas, SQL queries, command traces); `docs/tickets/TKT-083-b1-admin-runbook.md`
- Index updated (`docs/tickets/README.md`); session: `docs/sessions/2026-09-13.md` (23:54 section) + `docs/sessions/2026-09-14.md` (00:41 section)
- Not pushed (local only); gateway restart on new base64-decode code verified (201 tenant create); 77/77 jest green; 7/7 scratch-Postgres flows; 14/14 hermetic tests

### Follow-ups

- Revoke subcommand (TKT-082 deferred); Keycloak population path (Phase 2); Bun adapter + durable store (future slice); `ReapAbandoned` cron (post-executor verification)
