# Ticket: pgtest vector-extension install via ext-init path

- **Type:** feature
- **Priority:** P5
- **Tags:** devops, database
- **Status:** draft
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** project-manager (author/cutter); devops-deploy (implementer, pending); backend-testing (testing, pending); devops-qa (QA, pending); supervisor (closer, pending)
- **Created:** 2026-10-13
- **Linked sessions:** `docs/sessions/2026-10-13.md`

## Goal

Commit the initdb-branch install mechanism for the pgvector extension on the sanctioned pgtest scratch venue (port 15432), mirroring the AGE precedent, so a later coordinated recycle activates it — with NO recycle, redeploy, or role change performed in this ticket.

## Background / context

- **Precedent:** [TKT-251](TKT-251-pgtest-age-image.md) — the AGE ext-init.sql initdb-branch pattern (numbered init file + ConfigMap mount wiring, bootstrap-superuser context, fail-loud), decision rows, and scope boundaries. Cited here, not duplicated: this ticket applies the same shape to `vector`.
- **Infra finding (cited, not re-probed):** vector 0.8.6 bits are present-but-uninstalled on 15432; the test role is NOSUPERUSER by design and cannot `CREATE` the extension itself; AGE 1.8.0 is already live via the TKT-251 mechanism; venue suites also env-gate by design.
- **Parent:** none — standalone infra ticket (no parent, no subticket axis; one lane, one close bar).

## Scope

- In scope:
  - Numbered init file carrying `CREATE EXTENSION IF NOT EXISTS vector;` for database `csprngtest`, placed in the initdb-branch mechanism (`docker-entrypoint-initdb.d`, bootstrap-superuser context, fail-loud convention).
  - ConfigMap + subPath mount wiring for the new init file, at parity with the AGE step.
  - Ticket + index record; tracked recycle+assert follow-up (named, not executed).
- Out of scope / non-goals:
  - Pod recycle / redeploy — REJECTED in this ticket: shared emptyDir wipe needs separate coordinated instruction.
  - Any Tilt / kubectl invocation.
  - Test-role privilege changes — the role stays NOSUPERUSER / NOBYPASSRLS by design.
  - Durable cluster (5432) — scratch venue only.
  - Provisioner flip — not this ticket.

## Prerequisites

WHAT infra: sanctioned scratch venue — DSN `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (role `csprngtest_app` NOSUPERUSER NOBYPASSRLS, database `csprngtest`); Tilt resource `pgtest` (port-forward 15432); init mechanism `infrastructure/kustomize/infra/pgtest/` (owner: devops-deploy, this ticket).
HOW to reach it: file-content bars only in this ticket (grep); no live probe required for the close bar.
WHO provisions it: devops-deploy owns the init SQL + mount wiring (this ticket); pod lifecycle activation is a separately coordinated follow-up.
STOP LINE: no recycle, no kubectl/Tilt, no 5432 contact in this ticket — record and stop if asked to activate inline.

## Plan

1. Add the numbered vector init file (owner: devops-deploy): `CREATE EXTENSION IF NOT EXISTS vector;` for `csprngtest` in the initdb-branch path, mirroring the AGE file's shape (switch to the venue DB where the precedent requires it; fail-loud convention).
2. Wire the ConfigMap + subPath mount at parity with the AGE step (owner: devops-deploy): same mechanism, alphabetical ordering per the established split; role-init untouched; role flags untouched.
3. Record the tracked recycle+assert follow-up (owner: devops-deploy): named follow-up (recycle coordinated separately + post-recycle `pg_extension` / role-flag asserts), referenced by AC4 — never executed here.
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-13 | Cut narrow mechanism-only ticket mirroring the TKT-251 AGE pattern, with recycle explicitly deferred to a coordinated follow-up | Three facts converge: (1) the install gap is identical in shape to AGE — bits present, extension uninstalled, only the bootstrap-superuser initdb moment may install it; (2) the AGE precedent already proved the numbered-file + mount pattern, so inventing a new shape adds review cost with zero signal; (3) the venue is shared emptyDir storage, so recycle wipes parallel-lane state and must be coordinated separately — bundling it here would gate a mechanical file change on a cross-lane scheduling decision | Bundle recycle into this ticket (rejected: couples a reviewable file change to a shared-state wipe needing separate instruction); install via the test role or provisioner (rejected: role flags are load-bearing for RLS evidence; provisioner scope belongs elsewhere) |

## Acceptance criteria

- [ ] AC1 — vector install line present in the init file: `grep -n 'CREATE EXTENSION IF NOT EXISTS vector;' <init-file>` → exactly one hit, exit 0.
- [ ] AC2 — mount/config wiring at parity with the AGE step: `grep -n -i 'ext-init\|extensions' infrastructure/kustomize/infra/pgtest/pgtest.yaml <configmap-file>` → the vector file is listed alongside the AGE file in the same ConfigMap + subPath mechanism, exit 0.
- [ ] AC3 — RECYCLE-GATED FOLLOW-UP, not close-blocking: role privileges unchanged post-activation — `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -c "SELECT rolname, rolsuper, rolbypassrls FROM pg_roles WHERE rolname='csprngtest_app';"` → `csprngtest_app | f | f`; asserted only post-recycle in the tracked follow-up, never in this ticket.
- [ ] AC4 — close bar is committed mechanism + tracked follow-up: `git log --oneline -- <init-file> <wiring-file>` shows the landing commit AND the follow-up (recycle+assert) is named in `## Verification`; no recycle performed — `kubectl`/Tilt never invoked.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

<Commands run and their evidence — implementer pastes grep bars per AC1/AC2; AC3 evidence lands post-recycle in the follow-up, not here.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: `go test ./... -coverprofile=coverage.out` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-266)

- `docs/tickets/TKT-266-pgtest-vector-ext-init.md` — new ticket (this file); commit SHA filed at landing.
- `docs/tickets/README.md` — index row added (status draft); same landing commit as above.

## Risks / open questions

- Recycle wipes shared venue state by design (emptyDir reset): activation re-runs initdb and drops live `csprngtest` rows — expected, not data loss; coordinated separately, never in this ticket.
- Vector pin source (`verify`): 0.8.0-range version cited from the infra finding; implementer confirms the exact `default_version` string against `pg_available_extensions` in the follow-up before pinning prose beyond the grep bar.
