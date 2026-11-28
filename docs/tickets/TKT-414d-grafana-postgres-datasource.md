<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-414d — Grafana Postgres datasource with read-only SQL panels

- **Type:** feature
- **Priority:** P2
- **Tags:** devops, security, dx
- **Status:** draft
- **Responsible agent:** devops-deploy (implementer accountable after dispatch)
- **Agents (lifecycle):** Supervisor — author/cutter and index row; devops-deploy (implementer, pending); devops-qa (QA gates, pending); security (required reviewer, pending); devops-lead (closer, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

Grafana can show selected operational data from Core's Postgres through a dedicated **read-only** datasource and SQL panels, without exposing PII, secrets, or a tenant-isolation bypass. The existing Loki/Tempo/Mimir dashboards are unchanged.

## Requirements

- **R1 — Dedicated least-privilege role.** A dev-only Postgres role used solely by Grafana: `NOSUPERUSER`, `NOBYPASSRLS`, no DDL, `SELECT` only on explicitly allowlisted objects, no access to secret-bearing tables. Supersedes: none.
- **R2 — Secret handling.** The role password lives in a Kubernetes Secret and reaches Grafana through `$ENV_VAR` expansion in `secureJsonData.password`; no literal password in any ConfigMap, ticket, dashboard, or log. Supersedes: none.
- **R3 — No PII or sensitive values in panels.** Panels carry non-PII aggregates only (e.g. counts by status over time); no email, display name, UUID, tenant/user/room/peer id, JWT, token, Stripe reference, idempotency key, SQL text, or raw external error prose in panel queries or rendered values. TKT-401 R3's denylist remains intact. Supersedes: none.
- **R4 — Tenant isolation.** Queries must not bypass RLS or read across tenant schemas by using a privileged role; if tenant data is queried, the datasource must be scoped to one fixed tenant via a read-only view and the role must remain subject to RLS. Supersedes: none.
- **R5 — ADR/topology gate.** ADR-006a is accepted and owns the observability topology (single OTLP Collector at 4317, traces→Tempo, logs→Loki, no new credential/host by the 414 family). A direct Grafana→Postgres read path is a new data path and must be ruled on before dispatch; this ticket carries that as a hard pre-flight check, not an implementation detail. Supersedes: none (no ADR text is changed by this ticket).
- **R6 — Hermetic proof.** Agents run text greps, read-only Kustomize renders and YAML/JSON parse checks only; no live DB role creation, Grafana restart or port-forward by agents. Supersedes: none.

## Background / context

With TKT-415's observability stack running, traces and logs appear, but Core's OTLP log export is intentionally narrower than terminal/file logs: Info-and-above only (`otlp_logs.go:156-157`), a closed attribute set (`otlp_logs.go:36-58`), TKT-401 R3 redaction, and ADR-006a D2 forbidding attribute-derived Loki labels. The user asked for SQL queries in Grafana to inspect operational data the redacted logs do not carry. Grafana provisioning supports `$ENV_VAR`/`${ENV_VAR}` expansion in `secureJsonData.password` (`https://grafana.com/docs/grafana/latest/administration/provisioning/`), so the credential can stay in a Secret. A Postgres datasource is a built-in Grafana plugin (no new dependency image). This is a Tilt/dev-stack change; deployed-cluster exposure is not in scope.

## Scope

- In scope: a provisioned Postgres datasource entry in `grafana.yaml`, a dev-only read-only role provisioning script, a Secret + Grafana pod env wiring, one dashboard JSON with non-PII aggregate SQL panels, this ticket/index/session record.
- Out of scope / non-goals: changing Core log content or TKT-401/409/414a redaction tiers, exporting DEBUG, tenant cross-schema reads, deployed-cluster Grafana, new Postgres instance, ALTER/CREATE on application tables, any label promotion in Loki.
- Interface boundaries: TKT-413 owns the shared-infra Kustomize placement (reused, not edited structurally); TKT-415 owns the current Grafana dashboards (left byte-identical); ADR-006a owns topology (R5 gate); TKT-401 R3 owns log redaction (unchanged); Postgres role/schema DDL authority remains with the database lane — this ticket provisions a role, not a table.

## Implementation details

- Datasource: add to `datasources.yaml` in `infrastructure/kustomize/infra/observability/grafana.yaml`: `name: Core Postgres`, `type: postgres`, `uid: csprng-db`, `access: proxy`, `editable: false`, `jsonData: {database: <dev db>, sslmode: disable, postgresVersion: 1300}`, `secureJsonData: {password: $CSPRNG_GRAFANA_DB_PASSWORD}`, `user: csprng_grafana_ro`.
- Secret/env: add a Secret `grafana-db` with key `password` and a Grafana pod env `CSPRNG_GRAFANA_DB_PASSWORD` from `secretKeyRef`, following the existing `grafana-admin` pattern in the same manifest. The literal password never appears in the repo.
- Role script: `apps/core/scripts/create-grafana-readonly-role.sh` (dev-only, user-run) executes a `psql` heredoc with `CREATE ROLE ... NOSUPERUSER NOBYPASSRLS LOGIN` and `GRANT SELECT` only on named, non-PII objects; password supplied via `psql -v grafana_password="$CSPRNG_GRAFANA_DB_PASSWORD"` and `:'grafana_password'`; `ON_ERROR_STOP=1`.
- Dashboard: add one provisioned JSON (`db-overview.json`) with aggregate panels only — e.g. booking counts by status over time or availability slot counts — using explicit column lists and no `SELECT *`. Queries live in the dashboard JSON, not in logs.
- No image/tag/port/Tiltfile change; no change to existing logs/spans/metrics dashboards.

## Prerequisites

- WHAT infra: existing dev Postgres from `setup-local.sh`, existing `grafana-admin` Secret pattern, existing Grafana ConfigMap mount. No new venue.
- WHO provisions it: user runs the dev-only role script once; agents do not create roles or restart pods.
- STOP LINE: if the dev DB or `psql` is unavailable, record the exact missing command in `## Verification` and use text/render bars only; never point at the durable cluster or 5432 as a fallback.

## Plan

1. Pre-flight: two read-only lanes (technical + lifecycle) plus security review on R1–R5; ADR-006a topology ruling (R5) must be ACCEPT before dispatch.
2. devops-deploy: land datasource + Secret wiring + role script + dashboard in scoped commits.
3. devops-qa: run AC1–AC8 verbatim; doc-integrity gate; paste outputs.
4. security: confirm role/RLS/PII bars; devops-lead: full A-floor code review with seven findings in `## Audit`.
5. Lead close-out: tick ACs from evidence, file SHAs, flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Cut a separate feature ticket for a Grafana Postgres datasource rather than widening TKT-415 or logging SQL text. | User chose "Postgres datasource + SQL panels" and "new ticket". Logging SQL text is forbidden by TKT-401 R3, and TKT-415 is a boot/no-data bugfix with a sealed audit. | Reopening TKT-415 (rejected by user for this work); emitting SQL in logs (rejected: TKT-401 R3 denylist and TKT-414a closed attribute set). |
| 2026-11-29 | Use a dedicated read-only role with Secret-backed password expansion. | Grafana docs support `$ENV_VAR` in `secureJsonData.password`; least privilege avoids giving Grafana the app's DB user, and `NOBYPASSRLS` preserves tenant isolation. | Reusing the app DB role (rejected: write/DDL power and RLS bypass); plaintext ConfigMap password (rejected: secret in repo). |

## Acceptance criteria

- [ ] **AC1 — Datasource declared. (R1)** Pass bar: `grep -Fq 'type: postgres' infrastructure/kustomize/infra/observability/grafana.yaml && grep -Fq 'uid: csprng-db' infrastructure/kustomize/infra/observability/grafana.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — Password via Secret expansion. (R2)** Pass bar: `grep -Fq 'password: $CSPRNG_GRAFANA_DB_PASSWORD' infrastructure/kustomize/infra/observability/grafana.yaml && ! grep -Eq 'password:[[:space:]]*[^$[:space:]]' infrastructure/kustomize/infra/observability/grafana.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC3 — Grafana env from Secret. (R2)** Pass bar: `grep -Fq 'CSPRNG_GRAFANA_DB_PASSWORD' infrastructure/kustomize/infra/observability/grafana.yaml && grep -Fq 'secretKeyRef' infrastructure/kustomize/infra/observability/grafana.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC4 — Least-privilege role. (R1/R4)** Pass bar: `grep -Fq 'NOSUPERUSER' apps/core/scripts/create-grafana-readonly-role.sh && grep -Fq 'NOBYPASSRLS' apps/core/scripts/create-grafana-readonly-role.sh && ! grep -Eq 'GRANT (ALL|INSERT|UPDATE|DELETE|CREATE)' apps/core/scripts/create-grafana-readonly-role.sh && echo OK` → exit `0`, output `OK`.
- [ ] **AC5 — No PII columns in dashboard SQL. (R3)** Pass bar: `! grep -Eqi 'email|display_name|jwt|bearer|stripe|idempotency|tenant_id|user_id' infrastructure/kustomize/infra/observability/grafana.yaml && echo OK` → exit `0`, output `OK`. Generic `token` is excluded from this bar because the pre-existing `automountServiceAccountToken: true` line in the same manifest would false-red it.
- [ ] **AC6 — No SELECT star. (R3)** Pass bar: `! grep -Eqi 'SELECT[[:space:]]+\*' infrastructure/kustomize/infra/observability/grafana.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC7 — Rendered overlay valid. (R6)** Pass bar: `kubectl kustomize infrastructure/kustomize/overlays/infra > tmp/tkt416-infra.yaml && grep -Fq 'csprng-db' tmp/tkt416-infra.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC8 — Doc integrity + review. (R1-R5)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`; `## Audit` carries a security verdict and a devops-lead `grade A`/`A+` row with seven findings.

## Files touched (TKT-414d)

| File | Date | Commit |
| ---- | ---- | ------ |
| `infrastructure/kustomize/infra/observability/grafana.yaml` | 2026-11-29 | pending |
| `apps/core/scripts/create-grafana-readonly-role.sh` | 2026-11-29 | pending |
| `docs/tickets/TKT-414d-grafana-postgres-datasource.md` | 2026-11-29 | pending |
| `docs/tickets/README.md` | 2026-11-29 | pending |
| `docs/sessions/2026-11-29.md` | 2026-11-29 | pending |

## Verification

_To be filled by devops-qa at close._

NO-LIVE-ACTIONS: no psql role creation, kubectl apply, Grafana restart or port-forward was executed by any agent on this ticket.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-29 | security | Pre-flight R1–R5 review | To be filled before dispatch |
| 2026-11-29 | devops-qa | QA gate: AC1–AC8 | To be filled at QA |
| 2026-11-29 | devops-lead | Code review — grade A | To be filled by independent reviewer |
| 2026-11-29 | devops-qa | Doc-integrity gate (final, read-only) | To be filled at close |
| 2026-11-29 | devops-lead | Close verdict + commit SHAs | To be filled at close |

## Risks / open questions

- R5 ADR-006a topology ruling is a hard pre-flight blocker; if the accepted ADR forbids a direct DB→Grafana path, this ticket needs a user-accepted amendment before dispatch.
- Tenant RLS enforcement with a non-app role must be proven by the security lane, not assumed.
- Dashboard SQL is provisioning content, not log content; TKT-401 R3's SQL-text denylist applies to emitted log records, not to dashboard definitions.
