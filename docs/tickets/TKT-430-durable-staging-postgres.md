<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Durable staging Postgres instance with a qualified RLS venue

- **Type:** feature
- **Priority:** P1
- **Tags:** devops, database, dx
- **Status:** in-progress
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** supervisor (author/cutter); devops-deploy (implementer, pending); database-lead (DB contract review, pending); devops-lead (QA/review, pending)
- **Created:** 2026-11-30
- **Linked sessions:** `docs/sessions/2026-11-30.md`

## Goal

Staging gets its own **durable** Percona PostgreSQL instance (`postgres-staging`) in the same local k3d cluster, owned by a `NOSUPERUSER NOBYPASSRLS` role so Core's production-shaped boot passes `CheckRLSVenue`; pgAdmin lists it alongside dev; `pgtest` stays the disposable test venue; dev Postgres/PVC are untouched. Core's staging DSN comes from the cluster-only Secret and points at the new instance.

## Requirements

- **R1 — Separate durable instance.** Add a new Percona Deployment/Service named `postgres-staging` with its own PVC `postgres-staging-data` under `infrastructure/kustomize/data/` (outside Tilt, `tilt down` safe), loaded only in staging manifests. Do not modify dev `postgres`/`postgres-data` or `pgtest`. `Supersedes: none`
- **R2 — Qualified RLS venue.** The instance MUST bootstrap a role `csprng_staging_app` with `NOSUPERUSER NOBYPASSRLS` owning its database and protected tables, with `ENABLE`/`FORCE ROW LEVEL SECURITY` applied by the committed migration chain. No superuser connection may be used by Core. `Supersedes: none`
- **R3 — Staging-only DSN.** Core's `DATABASE_URL` in Secret `core-openbao` MUST resolve to `postgres-staging:5432` when staging mode is active; native dev and `pgtest` DSNs stay unchanged. `Supersedes: none`
- **R4 — pgAdmin registration.** `infrastructure/kustomize/infra/pgadmin/deployment.yaml` `servers.json` and `pgpass` MUST include `postgres-staging` with the staging credentials/TLS, so an operator can administer staging from pgAdmin. `Supersedes: none`
- **R5 — Tests stay on pgtest.** The RLS/integration suites MUST keep using `CSPRNG_RLS_TEST_DATABASE_URL` at 15432 with `csprngtest_app`; nothing may point them at the new durable instance. `Supersedes: none`
- **R6 — Static verification only.** Agents may not provision a database, apply migrations, run `kubectl`/`tilt`/`docker`/port-forwards, or start a service. Provisioning/migration are user-run commands. `Supersedes: none`

## Background / context

Live Core boot under `ENV=staging` failed twice on the shared dev DB: `RLS venue unqualified` and `permission denied for table mint_outbox` (`server/live_session_trigger.go:1126`, `apps/core/internal/db/rls.go:271-305`). The venue requires a non-superuser/non-bypass role that **owns** `public.memberships`, `public.invitations`, `public.opaque_records` with RLS enabled + FORCED. The dev DB's bootstrap owner is the `csprng` superuser; reassigning ownership there would be destructive to dev data.

`pgtest` demonstrates the pattern: `infrastructure/kustomize/infra/pgtest/pgtest.yaml` is a separate Deployment/pod with `emptyDir` PGDATA and `role-init.sql` declaring `csprngtest_app NOSUPERUSER NOBYPASSRLS` plus a database it owns; Tilt forwards it on 15432 (`Tiltfile:210-212`). A staging instance uses the same topology but a durable PVC and a staging-only Service.

Dev TLS/certs: `generate-certs.sh:42` default services include `postgres`; adding `postgres-staging` (or documenting reuse of the dev cert with matching SAN) is required. pgAdmin `servers.json` currently has one server entry (`deployment.yaml:52-70`) and `.pgpass` has one host line (`:38`), so staging must be added there.

Rootless constraint (TKT-429): host load-balancer ports are 30080/30443; the new DB needs no host port-forward (ClusterIP only), or if one is added use a high port such as 15433 (never 5432/15432).

## Scope

- In scope: new staging-only kustomize manifests (Deployment, Service, init SQL/ConfigMaps), new PVC file in `kustomize/data/`, `generate-certs.sh` service list or cert reuse note, `pgadmin/deployment.yaml` (`servers.json` + `.pgpass`), `Tiltfile` staging-mode YAML/resource registration if needed, `fetch-openbao-token.sh` DSN translation for staging, ticket/session docs.
- Out of scope: dev Postgres, pgtest, app Dockerfiles/env/ports, prod deployment, cluster recreation, any agent-run service/provisioning command.

**Interface boundaries (consumed):** the staging overlay (`Tiltfile:66`) already loads `overlays/staging`; new staging manifests go there or a staging-only fragment Tilt loads. The Percona image and init SQL conventions come from `infra/percona/*`; this ticket clones them with staging names, not edits. `pgtest` is the disposable reference, read-only here.

## Implementation details

- PVC: `infrastructure/kustomize/data/postgres-staging-pvc.yaml`, 5Gi local-path, labeled staging; add to `kustomize/data/kustomization.yaml`. It is applied by `setup-local.sh` step 4, never by a Tilt overlay.
- Deployment: copy `infra/percona/deployment.yaml` shape to `infrastructure/kustomize/overlays/staging/postgres-staging.yaml` — name `postgres-staging`, label `app: postgres-staging`, `POSTGRES_USER=csprng_staging` (bootstrap superuser, ops only), `POSTGRES_DB=csprng_staging`, own `postgres-staging-data` PVC, TLS from a staging cert/Secret, init SQL mounting `10-staging-role.sql` that creates `csprng_staging_app LOGIN NOSUPERUSER NOBYPASSRLS` owning DB `csprng_staging`, plus extensions. Keep `Recreate` strategy and PGDATA subdir rule.
- Service: `postgres-staging` ClusterIP 5432; optionally an ExternalName alias if tooling expects one. Do not expose host 5432.
- Role/init SQL must be committed; migrations applied by the user with `cmd/migrate` using a DSN whose user is `csprng_staging_app`, so the protected tables are owned by that role. Record the exact user-run commands in `## Plan` with `client_encoding=UTF8` and the SQL_ASCII caveat.
- TLS: add `postgres-staging` to `generate-certs.sh:42` SERVICES or reuse dev cert only with evidenced SAN coverage; the deployment must mount a Secret name that setup-local.sh actually creates.
- pgAdmin: add a second `Servers` entry named e.g. `csprng staging Postgres`, host `postgres-staging.csprng.svc.cluster.local`, port 5432, maintenance DB `csprng_staging`, SSL cert/key paths; add matching `.pgpass` lines for `csprng_staging_app`/`csprng_staging` credentials. Use the same credential class as dev (dev-only, never committed live secret values).
- DSN: in staging mode, `fetch-openbao-token.sh` must translate/point `DATABASE_URL` to `postgres-staging:5432` with user `csprng_staging_app`; native dev keeps `postgres:5432`. Do not touch `pgtest` DSN.
- Ticket: BY ADDITION decision rows, user-run provisioning commands, verification; no AC ticks, no Status change, no close.

## Plan

1. Implement and statically verify manifests/certs/pgAdmin/DSN wiring.
2. **User-run** (agents never): provision the staging instance via setup-local/Tilt, apply migrations under `csprng_staging_app`, verify `kubectl` pod Ready and `/readyz` green.
3. Devops-lead code review (`A` floor) and doc-integrity gate before close.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-30 | Dedicated durable staging Percona over repairing dev DB ownership | The shared dev DB's protected tables are owned by a superuser; ALTER OWNER/GRANT would mutate dev data and still leave the venue fragile. | Repair dev DB (rejected: destructive, dev impact); relax the gate (rejected: makes RLS evidence vacuous); pgtest (rejected: disposable, house rules forbid dependencies). |
| 2026-11-30 | `in-progress` at cut | User explicitly chose "Dedicated staging Percona (Recommended)" and asked for pgAdmin registration. | Draft pre-flight (rejected: user-dispatched work). |
| 2026-11-30 | P1 | Staging Core cannot boot without a qualified venue. | Lower band (rejected: dead workload). |
| 2026-11-30 | Register staging in pgAdmin | User ruling: "need to admin staging in pgadmin / admit staging in pgadmin servers". | pgAdmin-only kubectl access (rejected: user asked for UI registration). |

## Acceptance criteria

- [ ] **AC1 — staging Deployment/Service/PVC exist.** `test -f <staging manifest>` + `test -f infrastructure/kustomize/data/postgres-staging-pvc.yaml` → exit 0; grep proves staging-only load.
- [ ] **AC2 — qualified role declared.** init SQL grep proves `csprng_staging_app` with `NOSUPERUSER NOBYPASSRLS` and DB ownership.
- [ ] **AC3 — dev/pgtest untouched.** grep proves no edit to dev `postgres`/`postgres-data` or pgtest files.
- [ ] **AC4 — pgAdmin lists staging.** `servers.json` contains staging host/DB and `.pgpass` contains staging credential line; YAML/JSON parse → 0.
- [ ] **AC5 — DSN staging-only.** grep proves staging DSN points at `postgres-staging` under staging mode and dev DSN unchanged.
- [ ] **AC6 — static gates.** YAML parse, `bash -n` on changed scripts, Starlark compile, doc-integrity REGRESSION=0, path-leak PASS.
- [ ] **AC7 — live proof (USER-RUN).** staging DB Ready, migrations applied, Core `/readyz` green, pgAdmin shows staging server. Unticked until user confirms.

## AC waivers

(none at cut; AC7 intentionally unticked while `in-progress`)

## Verification

Implementation lane pastes executed static evidence here BY ADDITION. No cluster/service command may appear.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-30 | devops-lead | Static gate + code review | pending |
| 2026-11-30 | devops-qa | Doc-integrity gate (FINAL, read-only) | pending |
| 2026-11-30 | devops-lead | Close verdict + commits | pending |

## Files touched (TKT-430)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-430-durable-staging-postgres.md` | 2026-11-30 | <cut commit> |
| `docs/tickets/README.md` (index row) | 2026-11-30 | <cut commit> |

### By-addition ruling (2026-11-30) — pgtest format, durable, same cluster

User: "staging should follow the pgtest format but durable ... keep in same instance". Pin: clone `infra/pgtest/pgtest.yaml`'s shape — a **separate Deployment/pod** with init SQL declaring a `NOSUPERUSER NOBYPASSRLS` role that owns its database, no namePrefix, plain dev posture — but swap `emptyDir` for a durable PVC in `kustomize/data/`, and run it in the **same k3d cluster** as dev and pgtest (no second cluster, registry or namespace). `pgtest` remains the disposable venue on 15432; dev `postgres` remains on 5432. This supersedes the earlier "TLS/staging cert" detail in Implementation details: staging follows pgtest's plain/no-TLS form unless a later live check shows Core requires TLS, recorded as a follow-up rather than assumed.

## Risks / open questions

- Cluster recreation wipes local-path PVC data (same boundary as dev); document, don't pretend otherwise.
- Migration chain application on a fresh DB is user-run; agents cannot verify live.
- pgAdmin credentials must stay dev-only and never be committed as live secrets; the existing dev pattern is a committed dev password, which this ticket mirrors deliberately.
