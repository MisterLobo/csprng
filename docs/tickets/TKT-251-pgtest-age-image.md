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

Assert + harden the DEPLOYED AGE on the sanctioned scratch path so the ADR-018a P4 cross-tenant negative runs fail-not-skip: the AGE 1.8.0 bits are proven present on the running 15432 server (implementer-probed same-day via `pg_available_extensions`), and this ticket reconciles the image ref to a single source of truth, installs the extension via the initdb-branch init path, and asserts it installed — so the `TestCrossTenantIsolation`-class harness executes against `csprngtest` with no `t.Skip` path, and the 106d isolation gate stays BLOCKED until that negative is green.

## Background / context

- **Parent:** none — standalone infra ticket (no parent, no subticket axis; one lane, one close bar).
- [ADR-018a Consequences P4 bars](../adr/ADR-018a-search-enrichment-placement.md) (line 74 area): the 106d rescope MUST run a NON-SKIPPABLE cross-tenant negative on ONE pinned primary — a pgtest-with-AGE image extending the existing pgtest image/manifest, served on the sanctioned scratch path (port 15432). Owners split: backend-lead flips the 106k provisioner's best-effort `age`-extension posture to REQUIRED on the test path; devops owns the image build + Tilt wiring; the AGE extension version + Apache-2.0 license pin are named in the image ticket (this ticket) — explicitly deferred here, not waived. Block rule: image unavailable → the 106d isolation gate stays BLOCKED.
- Depends: [TKT-106d](TKT-106d-graph-relation-enrichment.md) (consumer of the negative — rescope pending ADR-018a acceptance, now accepted), [TKT-106k](TKT-106k-graph-schema-apache-age.md) (provisioner precedent: best-effort `age` posture at `internal/provision/provisioner.go:511`, `optionalTenantExtensions()` at `internal/models/tenant.go:624`).
- Advisory input BE-1 (ADR-018a Advisories): backend-lead tracks this image-ticket number alongside the 106d rescope.
- Verified findings, recorded 2026-10-09 (evidence for the rescope below — cited, not re-probed):
  - **AGE 1.8.0 bits ARE deployed.** `infrastructure/kustomize/infra/pgtest/Dockerfile` Stage 1 builds AGE from source (`ARG AGE_VERSION=release/PG18/1.8.0`, line 11; clone lines 72-76) with build-time asserts (lines 105-109), and Stage 2 copies `age.so` + `age.control` + `age--*.sql` into the runtime (lines 123-137) with runtime asserts (lines 143-152). `Tiltfile:33-40` builds `localhost:5005/csprng/pgtest` ("Percona 18.4 + Apache AGE"). The RUNNING 15432 server lists `age` 1.8.0 in `pg_available_extensions` (implementer-probed same-day; that view only lists files present on the server) — see `docs/sessions/2026-10-09.md` 17:14:35 (AC4 BLOCKED evidence: "AGE 1.8.0 available but not installed") and 17:19:18 (supervisor verification answer).
  - **The gap is INSTALLATION, not bits.** `csprngtest` has no `age` row in `pg_extension`; AGE is untrusted → `CREATE EXTENSION` requires superuser; the test role `csprngtest_app` is NOSUPERUSER BY DESIGN (load-bearing for RLS evidence — untouchable); the 106k provisioner's best-effort `CreateGraph` never installed it on this DB.
  - **The init mechanism exists.** `infrastructure/kustomize/infra/pgtest/role-init.sql` runs via `docker_process_init_files` inside the empty-PGDATA initdb branch (bootstrap-superuser context, fail-loud; see `role-init.sql:16-21` and the `pgtest.yaml:86-88` subPath mount) — the correct home for a `CREATE EXTENSION IF NOT EXISTS age` install step; restart = full reset (emptyDir, `pgtest.yaml:110-115`) = reinstall.
  - **REF MISMATCH open.** `pgtest.yaml:55` says `localhost:5002/csprng/pgtest:latest`, `Tiltfile:34` builds `localhost:5005/csprng/pgtest`, `imagePullPolicy: IfNotPresent` (`pgtest.yaml:56`) + `:latest` — stale-image hazard. Reconcile to one source of truth as assert-then-pin work (this ticket records the reconciliation; it does not assert which ref is live without a pod read, which this docs-only ticket is forbidden from doing).
- Substrate note (unchanged): `infrastructure/kustomize/infra/kustomization.yaml:41-51` notes age/pgvector/pg_tde ship in the image with install-on-first-init via ConfigMap mounts. Against that, TKT-106k's decision log records the test venue as NOT having AGE installed (hence best-effort). This ticket resolves the contradiction by installing + asserting the pinned extension — not by rebuilding what the probe proves present.

## Scope

- In scope:
  - (a) Bits assertion: `pg_available_extensions` probe bar proving AGE 1.8.0 files present on the running 15432 server.
  - (b) 5002-vs-5005 reconciliation to a single image ref (assert-then-pin; `Tiltfile` + `pgtest.yaml` agree; `:latest` + `IfNotPresent` stale-image hazard retired).
  - (c) Init-path install-step DESIGN: `CREATE EXTENSION IF NOT EXISTS age` in the initdb-branch mechanism (`role-init.sql` / its ConfigMap mount) for database `csprngtest`, running in the bootstrap-superuser context; pod recycle to effect it is PLANNED with an explicit-user-instruction gate stated — never performed in this ticket without it.
  - (d) Version 1.8.0 + Apache-2.0 pins from the upstream source (`Dockerfile:11` `ARG AGE_VERSION=release/PG18/1.8.0` against `https://github.com/apache/age.git`; license Apache-2.0 per the apache/age upstream, `verify`-tagged until a reviewer cites the exact release tag).
  - (e) BE-1 provisioner-flip coordination handoff with backend-lead (unchanged: owner backend-lead, executed in the 106d rescope; the flip itself is NOT implemented here).
  - (f) AC4-green assertion as the close bar (negative runs fail-not-skip on the installed extension).
- Out of scope / non-goals:
  - Rebuilding AGE from source — REJECTED: bits proven present by the same-day probe; rebuild only if the bits assertion fails, recorded as the conditional fallback AC (see AC6 + Decision log).
  - Touching the test role's privileges — REJECTED: RLS evidence depends on NOSUPERUSER/NOBYPASSRLS; the role is untouchable.
  - No production / durable-cluster images — scratch venue only.
  - No CI-cluster changes unless this ticket's evidence proves them needed (then filed as a follow-up, never inline).
  - Provisioner-flip implementation — backend-lead's, in the 106d rescope (BE-1), unchanged.

## Prerequisites

WHAT infra: the sanctioned scratch venue — DSN `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (role `csprngtest_app` NOSUPERUSER NOBYPASSRLS, database `csprngtest`); Tilt resource `pgtest` (port-forward 15432); image build context `infrastructure/kustomize/infra/pgtest/` (owner: devops, this ticket); init mechanism `infrastructure/kustomize/infra/pgtest/role-init.sql` via the `pgtest-role-init` ConfigMap mount (`pgtest.yaml:86-88`, `pgtest.yaml:116-118`).
HOW to reach it: probe first — `pg_isready -h localhost -p 15432` (or `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -c 'select 1'`). A closed port normally means the `pgtest` pod is not scheduled, not that the venue does not exist.
WHO provisions it: devops owns the image + Tilt wiring + init-path install step (this ticket); the `pgtest` pod lifecycle is owned by the Tilt infra overlay (`Tiltfile:80-83`, standalone by design, nothing may depend on it).
STOP LINE: if 15432 is unreachable, record the missing path and STOP — never fall back to 5432 (durable cluster; isolation tests there assert nothing), never improvise a role, database, or port, never touch shared venues as fallback. Per hard rule 5, image builds, pod recycles/redeploys, and any kubectl/docker/tilt invocation run ONLY on explicit user instruction — this ticket PLANS those steps (Plan step 4), never performs them.

## Plan

1. Assert the bits (owner: devops): run the AC1 `pg_available_extensions` probe against 15432 (probe-first per Prerequisites). Green → the rebuild stays rejected and the ticket proceeds down this plan; red → fall through to the AC6 conditional-fallback design only. (owner: devops)
2. Reconcile the image ref to a single source of truth (owner: devops): assert-then-pin — read `Tiltfile` `docker_build` ref + `pgtest.yaml` image field, pick one registry:port + repo, retire the `:latest` + `IfNotPresent` stale-image hazard (pin the tag or the pull policy explicitly); keep the sanctioned 15432 port-forward and the standalone posture (`Tiltfile:80-83`); assert no new `resource_deps` on `pgtest`. Record the chosen ref + reasoning in the Decision log.
3. Design the init-path install step (owner: devops): `CREATE EXTENSION IF NOT EXISTS age` placed in the initdb-branch mechanism (`role-init.sql` and/or its ConfigMap wiring) so it executes in the bootstrap-superuser context on database `csprngtest` at initdb time; fail-loud (`ON_ERROR_STOP=1` convention); restart = full reset (emptyDir) = reinstall, stated as the mechanism's own semantics. Never touches the test role's privileges; never implements the provisioner flip.
4. Recycle to effect the install — PLANNED, GATED ON EXPLICIT USER INSTRUCTION (owner: devops, performer: user). Per hard rule 5, image builds, pod recycles/redeploys, and any kubectl/docker/tilt invocation run ONLY on explicit user instruction — this ticket plans this step and never performs it without that instruction. State the gate twice: here and in Prerequisites. Expected effect: pod recreate → fresh PGDATA → initdb re-runs → role + database + `age` extension re-declared from scratch.
5. Assert green end-to-end (owner: devops, with backend-testing): AC3 install-present (`pg_extension` row = pin), then AC4 negative fail-not-skip (red-on-plant, green-on-clean); record the block rule (negative not green → 106d isolation gate BLOCKED) in the Decision log.
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-09 | Extend the existing pgtest image/manifest rather than provisioning a new cluster or a CI-side venue | The sanctioned 15432 path is the only venue where isolation tests assert anything (superuser/BYPASSRLS roles never evaluate RLS); extending the owned image reuses the Tilt build, the role-init ConfigMap mechanism, and the emptyDir reset semantics instead of inventing a second venue that parallel lanes must discover and clean up | New dedicated cluster (rejected: ownerless infra with no Tilt wiring, no reset story, collides with the no-improvised-venues rule); CI-side "AGE-capable venue" alternative (rejected in ADR-018a round-2: ownerless — removed, single pinned primary stands) |
| 2026-10-09 | devops dispatches this ticket with backend-lead coordination on the provisioner flip (not a joint implementation) | One ticket = one lane, one close bar: the image + Tilt wiring is devops-owned and independently landable, while the best-effort→REQUIRED flip lives in backend-lead's 106d rescope (BE-1); coordination is a handoff line with a named owner, keeping the close bar mechanical on both sides | Joint devops+backend implementation ticket (rejected: two lanes, two close bars — the image would gate on provisioner code review and the flip would gate on image builds, a backward gate in both directions) |
| 2026-10-09 | RESCOPE build-shape → harden/assert-shape: bits-vs-installed split per supervisor-verified findings | Three evidence points force the split: (1) bits ARE deployed — Dockerfile Stage 1 builds AGE from source with build-time asserts plus Stage 2 copies with runtime asserts, Tiltfile builds the image, and the RUNNING 15432 server lists age 1.8.0 in pg_available_extensions (that view only lists files present on the server); (2) the gap is INSTALLATION — csprngtest has no age row in pg_extension, AGE is untrusted so CREATE EXTENSION needs superuser, the test role is NOSUPERUSER by design, and the 106k provisioner best-effort never installed it on this DB; (3) the init mechanism EXISTS — role-init.sql runs via docker_process_init_files in the empty-PGDATA initdb branch in bootstrap-superuser context, the correct home for the install step. Delivering another image would re-prove what the probe already proves | Keep the build-shape goal (rejected: burns a rebuild + redeploy to re-establish a fact already in evidence, and leaves the actual gap — installation — unaddressed) |
| 2026-10-09 | Rebuilding AGE from source REJECTED; docker-build demoted to conditional fallback (AC6) | Unnecessary per the same-day probe: the bits assertion (AC1) is the gate, and while it is green a rebuild changes nothing the negative can observe. The fallback stays designed — not deleted — so a red AC1 has a named path instead of a rescoped ticket | Rebuild-first (rejected: cost without signal — new image, new pull, same uninstalled state on the live DB until the init path runs anyway) |
| 2026-10-09 | Install via the initdb-branch init path (CREATE EXTENSION IF NOT EXISTS age for csprngtest), not via the test role or the provisioner | Three constraints converge: (1) superuser context exists ONLY at initdb — the bootstrap superuser runs docker_process_init_files fail-loud before anything connects, and it is the sole superuser moment this ticket may use; (2) the test role is unchangeable — NOSUPERUSER/NOBYPASSRLS are load-bearing for RLS evidence, so granting it CREATE rights would make every isolation assertion vacuous; (3) the provisioner best-effort is insufficient for this DB — it never installed AGE here and its flip belongs to backend-lead's 106d rescope (BE-1), not this ticket. Restart = full reset (emptyDir) = reinstall is the mechanism's own semantics, so the install is durable across resets by construction | GRANT/CREATE via the test role (rejected: destroys the venue's evidentiary value); provisioner-flip-as-install (rejected: wrong owner, wrong ticket, and still needs the init path for the current DB state) |
| 2026-10-09 | Reconcile 5002-vs-5005 to one source of truth as assert-then-pin work | pgtest.yaml:55 (5002) vs Tiltfile:34 (5005) plus :latest with IfNotPresent is the exact stale-image hazard class already recorded (Tiltfile:51-57 durable-postgres pull failure): a node that cannot reach the built registry, or a cached :latest that predates the AGE stages, silently serves the wrong image. This ticket asserts which ref is live (a pod read, gated on user instruction like all pod actions) and then pins one ref — it does not guess the live ref from the desk | Assume-5005 / assume-5002 (rejected: a silent assumption here replays the recorded pull failure); leave both (rejected: the next reader rebuilds one ref and runs the other) |

## Acceptance criteria

- [ ] AC1 — AGE bits asserted present on the running venue: `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -c "SELECT name, default_version FROM pg_available_extensions WHERE name='age';"` → one row, `default_version` = 1.8.0 (probe 15432 first per Prerequisites; closed port = pod unscheduled, record + stop).
- [ ] AC2 — image ref is a single source of truth: `grep -n 'csprng/pgtest' Tiltfile infrastructure/kustomize/infra/pgtest/pgtest.yaml` → every hit names the SAME registry:port + repo (no 5002-vs-5005 split), and the `:latest` + `IfNotPresent` stale-image hazard is retired (tag pinned or pull policy explicit) with the chosen ref + reasoning recorded in the Decision log.
- [ ] AC3 — `age` extension installed at the pinned version in the sanctioned venue: `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -c "SELECT extversion FROM pg_extension WHERE extname='age';"` → one row, `extversion` = 1.8.0 (effected by the init-path install step + gated recycle; probe 15432 first per Prerequisites).
- [ ] AC4 — cross-tenant negative runs fail-not-skip on the venue: plant one unpredicated vertex read → `go test ./internal/graph/ -run TestCrossTenantIsolation -v` → FAIL (exit ≠ 0, no `Skipped` line); restore the predicate → same command → PASS (exit 0) (`verify`: exact harness path is owned by the 106d rescope; this ticket asserts the venue half — AGE installed, no skip path taken).
- [ ] AC5 — provisioner-flip coordination green: backend-lead handoff line recorded in `## Verification` (flip commit/row pointer in the 106d rescope, best-effort→REQUIRED on the test path) and `CSPRNG_RLS_TEST_DATABASE_URL=<15432-DSN> go test ./internal/provision/ -v` → exit 0 with zero skipped AGE tests (no `t.Skip` path exercised).
- [ ] AC6 — CONDITIONAL FALLBACK only (demoted old AC1): runs if and only if AC1 is red (bits absent): `docker build -f infrastructure/kustomize/infra/pgtest/Dockerfile infrastructure/kustomize/infra/pgtest -t <pinned-tag-per-decision-log>` → exit 0, image tagged with the pinned AGE version (runs on explicit user instruction per hard rule 5; skipped without trace while AC1 is green).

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

- Upstream AGE pin source (`verify`): version 1.8.0 is pinned from `Dockerfile:11` (`ARG AGE_VERSION=release/PG18/1.8.0` against `https://github.com/apache/age.git`); Apache-2.0 is the apache/age upstream license, `verify`-tagged until a reviewer cites the exact release tag + LICENSE — no version invented without a cited source.
- Base-image tag drift (`verify`): `Dockerfile` builds `FROM percona/percona-distribution-postgresql:18.6` while the `Tiltfile:30` comment and `pgtest.yaml:22` claim 18.4 — reconciled alongside the ref pin in Plan step 2 (comment-only if the runtime is 18.6 everywhere, recorded in the Decision log).
- Tilt wiring blast radius on other pgtest consumers (`verify`: quick glob — `Tiltfile` docker_build + `k8s_resource workload='pgtest'`, `infrastructure/kustomize/infra/pgtest/*`, `apps/core/scripts/provision-rls-venue.sh`, `apps/core/scripts/test.sh`, venue-asserting suites `internal/db/rls_integration_test.go`, `internal/booking/bun_store_integration_test.go`, `internal/s5campaign/venue_test.go`, `internal/s5split/venue_test.go`, `internal/graph/zz_*_test.go`, `internal/server/auth_grpc_*_test.go`): an image-ref change moves every consumer at once — mitigated by keeping the 15432 DSN/role/database contract byte-identical and asserting AC3 before any consumer re-runs.
- Recycle wipes venue state by design (emptyDir reset): the gated recycle re-runs initdb, so any rows/migrations applied to the live `csprngtest` DB vanish with it — expected, not data loss; AC3 + AC4 re-run after the recycle, never before.
