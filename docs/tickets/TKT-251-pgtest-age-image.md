# Ticket: pgtest-with-AGE venue image for the P4 cross-tenant negative

- **Type:** feature
- **Priority:** P5
- **Tags:** devops, database
- **Status:** draft
- **Responsible agent:** devops
- **Agents (lifecycle):** project-manager (author/cutter); devops (implementer, pending); backend-testing (testing, pending); devops-qa (QA, pending); devops-lead (closer, pending)
- **Created:** 2026-10-09
- **Linked sessions:** `docs/sessions/2026-10-09.md`

## Goal

Deliver an AGE-capable pgtest image on the sanctioned scratch path so the ADR-018a P4 cross-tenant negative runs fail-not-skip: the `csprngtest` venue at port 15432 exposes a pinned Apache AGE extension, the `TestCrossTenantIsolation`-class harness executes against it with no `t.Skip` path, and the 106d isolation gate stays BLOCKED until that negative is green.

## Background / context

- **Parent:** none — standalone infra ticket (no parent, no subticket axis; one lane, one close bar).
- [ADR-018a Consequences P4 bars](../adr/ADR-018a-search-enrichment-placement.md) (line 74 area): the 106d rescope MUST run a NON-SKIPPABLE cross-tenant negative on ONE pinned primary — a pgtest-with-AGE image extending the existing pgtest image/manifest, served on the sanctioned scratch path (port 15432). Owners split: backend-lead flips the 106k provisioner's best-effort `age`-extension posture to REQUIRED on the test path; devops owns the image build + Tilt wiring; the AGE extension version + Apache-2.0 license pin are named in the image ticket (this ticket) — explicitly deferred here, not waived. Block rule: image unavailable → the 106d isolation gate stays BLOCKED.
- Depends: [TKT-106d](TKT-106d-graph-relation-enrichment.md) (consumer of the negative — rescope pending ADR-018a acceptance, now accepted), [TKT-106k](TKT-106k-graph-schema-apache-age.md) (provisioner precedent: best-effort `age` posture at `internal/provision/provisioner.go:511`, `optionalTenantExtensions()` at `internal/models/tenant.go:624`).
- Advisory input BE-1 (ADR-018a Advisories): backend-lead tracks this image-ticket number alongside the 106d rescope.
- Image substrate as built: `Tiltfile:30-40` builds `localhost:5005/csprng/pgtest` from `infrastructure/kustomize/infra/pgtest/Dockerfile` (comment claims Percona 18.4 + AGE compiled from source, pg_tde preserved); `infrastructure/kustomize/infra/pgtest/pgtest.yaml:55` references `localhost:5002/csprng/pgtest:latest` (`verify`: 5002-vs-5005 ref reconciliation is Plan step 3 work); `infrastructure/kustomize/infra/kustomization.yaml:41-51` notes age/pgvector/pg_tde ship in the image with install-on-first-init via ConfigMap mounts. Against that, TKT-106k's decision log records the test venue as NOT having AGE installed (hence best-effort). This ticket resolves the contradiction with a pinned, asserted extension — not a comment claim.

## Scope

- In scope:
  - AGE-capable pgtest image extending the existing pgtest base (`infrastructure/kustomize/infra/pgtest/Dockerfile`): Apache AGE extension compiled/packaged with an explicit upstream version pin + Apache-2.0 license pin recorded in the Decision log with its pin source.
  - Tilt / `pgtest.yaml` wiring: image ref reconciliation, `pgtest` resource stays standalone with port-forward 15432 (`Tiltfile:80-83`), nothing new may depend on it.
  - Provisioner-flip coordination point with backend-lead: this ticket records the handoff line (owner backend-lead, executed in the 106d rescope per BE-1); the flip itself is NOT implemented here.
  - Harness naming: `TestCrossTenantIsolation`-class negative; fail-not-skip assertion (`t.Fail`, no `t.Skip` path exists).
- Out of scope / non-goals:
  - No production / durable-cluster images — scratch venue only.
  - No CI-cluster changes unless this ticket's evidence proves them needed (then filed as a follow-up, never inline).
  - No AGE version invention without an upstream pin source — the version comes from apache/age releases (or the Percona distribution manifest), tagged `verify` until cited.

## Prerequisites

WHAT infra: the sanctioned scratch venue — DSN `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (role `csprngtest_app` NOSUPERUSER NOBYPASSRLS, database `csprngtest`); Tilt resource `pgtest` (port-forward 15432); image build context `infrastructure/kustomize/infra/pgtest/` (owner: devops, this ticket).
HOW to reach it: probe first — `pg_isready -h localhost -p 15432` (or `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -c 'select 1'`). A closed port normally means the `pgtest` pod is not scheduled, not that the venue does not exist.
WHO provisions it: devops owns the image + Tilt wiring (this ticket); the `pgtest` pod lifecycle is owned by the Tilt infra overlay (`Tiltfile:80-83`, standalone by design, nothing may depend on it).
STOP LINE: if 15432 is unreachable, record the missing path and STOP — never fall back to 5432 (durable cluster; isolation tests there assert nothing), never improvise a role, database, or port, never touch shared venues as fallback. Per hard rule 5, image builds and pod restarts run only on explicit user instruction.

## Plan

1. Pin the AGE version + Apache-2.0 license from the upstream source (apache/age release tag or Percona distribution manifest, `verify` until cited); record pin + source + reasoning in the Decision log. (owner: devops)
2. Extend/verify the pgtest image (`infrastructure/kustomize/infra/pgtest/Dockerfile`) ships the pinned AGE with pg_tde preserved; build context unchanged (`Tiltfile:33-40`). (owner: devops)
3. Tilt / `pgtest.yaml` wiring: reconcile the image ref (`verify`: `pgtest.yaml:55` says 5002, `Tiltfile:34` builds 5005); keep the sanctioned 15432 port-forward and the standalone posture (`Tiltfile:80-83`); assert no new `resource_deps` on `pgtest`. (owner: devops)
4. Coordination handoff with backend-lead: provisioner best-effort→REQUIRED flip on the test path is backend-lead's work in the 106d rescope (BE-1); this ticket records the handoff line (next ticket, entry state, pointer to close evidence) and never implements the flip. (owner: backend-lead, coordinated by devops)
5. Assert the venue contract end-to-end: `age` installed in `csprngtest`, harness named `TestCrossTenantIsolation`-class, fail-not-skip (`t.Fail`, no `t.Skip`); record the block rule (image unavailable → 106d isolation gate BLOCKED) in the Decision log. (owner: devops, with backend-testing)
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-09 | Extend the existing pgtest image/manifest rather than provisioning a new cluster or a CI-side venue | The sanctioned 15432 path is the only venue where isolation tests assert anything (superuser/BYPASSRLS roles never evaluate RLS); extending the owned image reuses the Tilt build, the role-init ConfigMap mechanism, and the emptyDir reset semantics instead of inventing a second venue that parallel lanes must discover and clean up | New dedicated cluster (rejected: ownerless infra with no Tilt wiring, no reset story, collides with the no-improvised-venues rule); CI-side "AGE-capable venue" alternative (rejected in ADR-018a round-2: ownerless — removed, single pinned primary stands) |
| 2026-10-09 | devops dispatches this ticket with backend-lead coordination on the provisioner flip (not a joint implementation) | One ticket = one lane, one close bar: the image + Tilt wiring is devops-owned and independently landable, while the best-effort→REQUIRED flip lives in backend-lead's 106d rescope (BE-1); coordination is a handoff line with a named owner, keeping the close bar mechanical on both sides | Joint devops+backend implementation ticket (rejected: two lanes, two close bars — the image would gate on provisioner code review and the flip would gate on image builds, a backward gate in both directions) |

## Acceptance criteria

- [ ] AC1 — pgtest-with-AGE image builds from the pinned Dockerfile context: `docker build -f infrastructure/kustomize/infra/pgtest/Dockerfile infrastructure/kustomize/infra/pgtest -t <pinned-tag-per-decision-log>` → exit 0, image tagged with the pinned AGE version (runs on explicit user instruction per hard rule 5).
- [ ] AC2 — `age` extension present at the pinned version in the sanctioned venue: `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -c "SELECT extversion FROM pg_extension WHERE extname='age';"` → one row, `extversion` equals the Decision-log pin (probe 15432 first per Prerequisites; closed port = pod unscheduled, record + stop).
- [ ] AC3 — cross-tenant negative runs fail-not-skip on the venue: plant one unpredicated vertex read → `go test ./internal/graph/ -run TestCrossTenantIsolation -v` → FAIL (exit ≠ 0, no `Skipped` line); restore the predicate → same command → PASS (exit 0) (`verify`: exact harness path is owned by the 106d rescope; this ticket asserts the venue half — AGE present, no skip path taken).
- [ ] AC4 — provisioner-flip coordination green: backend-lead handoff line recorded in `## Verification` (flip commit/row pointer in the 106d rescope, best-effort→REQUIRED on the test path) and `CSPRNG_RLS_TEST_DATABASE_URL=<15432-DSN> go test ./internal/provision/ -v` → exit 0 with zero skipped AGE tests (no `t.Skip` path exercised).

## Verification

<Commands run and their evidence — AC-by-AC command → output. Backend-lead provisioner-flip handoff line goes here when received.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: `go test ./... -coverprofile=coverage.out` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- Upstream AGE pin availability (`verify`): if apache/age has no release tag matching the Percona 18.4 base, the pin source becomes the Percona distribution manifest — devops records which source governed and why; no version is invented without a cited source.
- Tilt wiring blast radius on other pgtest consumers (`verify`: quick glob — `Tiltfile` docker_build + `k8s_resource workload='pgtest'`, `infrastructure/kustomize/infra/pgtest/*`, `apps/core/scripts/provision-rls-venue.sh`, `apps/core/scripts/test.sh`, venue-asserting suites `internal/db/rls_integration_test.go`, `internal/booking/bun_store_integration_test.go`, `internal/s5campaign/venue_test.go`, `internal/s5split/venue_test.go`, `internal/graph/zz_*_test.go`, `internal/server/auth_grpc_*_test.go`): an image-ref change moves every consumer at once — mitigated by keeping the 15432 DSN/role/database contract byte-identical and asserting AC2 before any consumer re-runs.
- 5002-vs-5005 image-ref discrepancy (`Tiltfile:34` builds 5005, `pgtest.yaml:55` references 5002; `Tiltfile:51-57` records the 5005-unreachable-from-node hazard on the durable workload): Plan step 3 reconciles explicitly — a silent assumption here replays the exact pull failure already recorded.
