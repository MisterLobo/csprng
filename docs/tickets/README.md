# Tickets index

Tracking for `docs/tickets/`. Filename format: `TKT-NNN-<short-slug>.md` (NNN = zero-padded, sequential by creation). Status lifecycle: `draft` → `open` → `in-progress` → `qa` → `done`, or `closed` (canceled, superseded by another ticket, or merged — always record why). Handoff rule: when a design ticket closes (`done`), its recorded dependents (`Build:` links, `Depends` lines) open — the closer verifies the handoff. Decomposition rule: big features (multi-slice, multi-agent, phased) MUST be broken into smaller scoped tickets — either phase children (`TKT-NNNa`, `TKT-NNNb`, … under parent `TKT-NNN`, e.g. TKT-106 → 106a–106h) or design→build splits (e.g. TKT-142 → TKT-149); the parent carries the goal + phase map + sequencing, each child its own scope/ACs/gates, and the parent closes only when its children close (or defer explicitly with follow-ups). Detail lives in the ticket file; the Supervisor updates this index when a ticket opens or closes.

Tags use a shared area vocabulary (max 3 per ticket, most-specific first): `architecture`, `backend`, `frontend`, `database`, `devops`, `security`, `crypto`, `research`, `process`, `docs`, `dx`, `vision`, `design` (`design` marks design-phase tickets; build tickets carry area tags only). Tickets carry them in a `- **Tags:**` header line; this table mirrors them.

| Ticket                                                   | Title                                                                       | Type     | Tags                             | Status      |
| -------------------------------------------------------- | --------------------------------------------------------------------------- | -------- | -------------------------------- | ----------- |
| [TKT-001](TKT-001-commit-lint-setup.md)                  | Setup git commit lints and message formatting                               | feature  | dx, process                      | done        |
| [TKT-002](TKT-002-research-team.md)                      | Add research team + backend/frontend dev agents                             | feature  | process, research                | done        |
| [TKT-003](TKT-003-read-txt-vision-principles.md)         | Update read.txt with agreed privacy principles                              | docs     | docs, vision, security           | done        |
| [TKT-004](TKT-004-crypto-layers-doc.md)                  | Official crypto-layers doc for agents                                       | docs     | crypto, security, docs           | done        |
| [TKT-005](TKT-005-platform-architecture-design.md)       | Platform architecture and design docs                                       | docs     | architecture, docs               | done        |
| [TKT-006](TKT-006-testing-agents.md)                     | Testing agents for backend/frontend teams                                   | feature  | process                          | done        |
| [TKT-007](TKT-007-architecture-diagram-tech-stacks.md)   | Architecture diagram + recommended tech stacks                              | docs     | architecture, docs               | done        |
| [TKT-008](TKT-008-adopt-temporal.md)                     | Adopt Temporal for durable workflows                                        | docs     | architecture, docs               | done        |
| [TKT-009](TKT-009-auth-design.md)                        | Auth design OPAQUE-first, passkeys-next                                     | docs     | architecture, security, docs     | done        |
| [TKT-010](TKT-010-license-policy.md)                     | License-first policy with registry                                          | docs     | process, docs                    | done        |
| [TKT-011](TKT-011-consumer-discovery-pipeline.md)        | Consumer-discovery pipeline design                                          | docs     | architecture, security, docs     | done        |
| [TKT-012](TKT-012-scaffold-runtimes.md)                  | Scaffold runtimes (Go, Python, Rust, NestJS, .NET)                          | feature  | devops, backend, dx              | draft       |
| [TKT-013](TKT-013-module-subsystem.md)                   | Module subsystem structure                                                  | feature  | architecture, backend, devops    | draft       |
| [TKT-014](TKT-014-local-infra-cluster.md)                | Local infra cluster (k3d, Docker Compose)                                   | feature  | devops, infrastructure           | done        |
| [TKT-015](TKT-015-waiver-agpl-observability.md)          | AGPL waiver for Grafana/Loki observability stack                            | research | license, observability, waiver   | draft       |
| [TKT-016](TKT-016-core-dual-mode-cli.md)                 | Core dual-mode HTTP+gRPC CLI                                                | feature  | runtime, core, dev-tooling       | superseded  |
| [TKT-017](TKT-017-core-grpc-server.md)                   | Core gRPC server with health checks                                         | feature  | runtime, core, grpc              | in-progress |
| [TKT-018](TKT-018-split-core-cmd.md)                     | Split core into cmd/core, cmd/migrate, cmd/admin                            | refactor | runtime, core, project-layout    | done        |
| [TKT-019](TKT-019-air-live-reload.md)                    | Air live-reload for core dev                                                | feature  | dev-tooling, core, dx            | done        |
| [TKT-020](TKT-020-delve-debugger.md)                     | Delve debugger support for core                                             | feature  | dev-tooling, core, dx, debugger  | done        |
| [TKT-021](TKT-021-test-suite.md)                         | Test suite for core (unit tests)                                            | feature  | testing, core, ci                | done        |
| [TKT-022](TKT-022-booking-scheduling-engine.md)          | Booking and scheduling engine ADR                                           | feature  | backend, database, workflow      | done        |
| [TKT-023](TKT-023-reliability-resilience-durability.md)  | Reliability, resilience, durability doc                                     | docs     | architecture, backend, devops    | done        |
| [TKT-024](TKT-024-architecture-doc.md)                   | Architecture overview doc                                                   | docs     | architecture, docs               | done        |
| [TKT-025](TKT-025-caching-design.md)                     | Caching design doc                                                          | docs     | architecture, backend            | done        |
| [TKT-026](TKT-026-bun-migration-runner.md)               | Migration system — core CLI diffs and versioning                            | feature  | backend, database, dev-tooling   | in-progress |
| [TKT-027](TKT-027-cli-tests.md)                          | CLI command tests for cmd/migrate and cmd/admin                             | feature  | testing, core, ci, dx            | done        |
| [TKT-028](TKT-028-hexagonal-architecture.md)             | Should we adopt hexagonal architecture?                                     | research | architecture, research, docs     | done        |
| [TKT-029](TKT-029-key-hierarchy-auth-review.md)          | Key hierarchy for auth review                                               | research | security, architecture, crypto   | done        |
| [TKT-030](TKT-030-setup-local-helm-repos.md)             | Fix setup-local missing nats/openbao helm repos                             | bugfix   | devops, dx                       | done        |
| [TKT-031](TKT-031-tilt-managed-dev.md)                   | Dev servers run via Tilt infra mode                                         | feature  | devops, dx                       | done        |
| [TKT-032](TKT-032-tilt-in-setup-local.md)                | Wrap Tilt invocation in setup-local                                         | feature  | devops, dx                       | done        |
| [TKT-033](TKT-033-infra-only-setup.md)                   | setup-local infra-only mode for native dev                                  | feature  | devops, dx                       | done        |
| [TKT-034](TKT-034-valkey-helm-repo.md)                   | Fix silent valkey helm repo failure in setup-local                          | bugfix   | devops, dx                       | done        |
| [TKT-035](TKT-035-tilt-always-modes.md)                  | Local dev always via Tilt, with or without infra                            | feature  | devops, dx                       | done        |
| [TKT-036](TKT-036-valkey-stale-repo.md)                  | Valkey repo still missing on real run (stale state)                         | bugfix   | devops, dx                       | done        |
| [TKT-038](TKT-038-helmfree-dev-infra.md)                 | Helm-free dev infra via Kustomize                                           | feature  | devops, dx                       | done        |
| [TKT-039](TKT-039-skip-existing-cluster.md)              | setup-local skips existing cluster instead of deleting                      | bugfix   | devops, dx                       | done        |
| [TKT-040](TKT-040-adopt-helm-workloads.md)               | Adopt (not replace) Helm-created workloads                                  | bugfix   | devops, dx                       | done        |
| [TKT-041](TKT-041-tls-infra.md)                          | Add TLS to all infra services (postgres,nats,valkey,openbao)                | feature  | devops                           | in-progress |
| [TKT-042](TKT-042-pgadmin-dev.md)                        | Add pgAdmin 4 to dev infrastructure                                         | feature  | devops                           | done        |
| [TKT-043](TKT-043-temporal-dev.md)                       | Deploy Temporal + Web UI (HTTPS) to dev infra                               | feature  | devops                           | done        |
| [TKT-044](TKT-044-onboarding-ux.md)                      | Onboarding UX mockups — Tenant/Provider/Client journeys                     | feature  | frontend, ux, onboarding         | done        |
| [TKT-045](TKT-045-auth-login-pages.md)                   | Auth/login pages — design and mockups                                       | feature  | frontend, ux, security           | done        |
| [TKT-046](TKT-046-cta-button-labels.md)                  | Dual-tenant CTA model — landing page + onboarding CTAs                      | feature  | frontend, ux, docs               | done        |
| [TKT-047](TKT-047-subdomain-provisioning-design.md)      | ADR-011 subdomain provisioning design update                                | docs     | architecture, backend, docs      | done        |
| [TKT-048](TKT-048-subdomain-provisioning-cli.md)         | CLI subdomain provisioning                                                  | feature  | backend, devops                  | done        |
| [TKT-049](TKT-049-tenant-journey-impl.md)                | Tenant journey implementation — wizard + provisioning wiring                | feature  | frontend, backend                | in-progress |
| [TKT-049b](TKT-049b-tenant-journey-audit.md)             | Tenant journey — wire AuditLogger                                           | patch    | backend, security                | in-progress |
| [TKT-050](TKT-050-provider-journey-impl.md)              | Provider journey implementation — invite accept + profile + availability    | feature  | frontend, backend                | draft       |
| [TKT-051](TKT-051-client-journey-impl.md)                | Client journey implementation — signup + discovery + first booking          | feature  | frontend, backend                | draft       |
| [TKT-052](TKT-052-rbac-rls-implementation.md)            | RBAC + RLS implementation                                                   | feature  | backend, security                | in-progress |
| [TKT-053](TKT-053-hexagonal-rollout.md)                  | Hexagonal rollout (incremental, membership context)                         | feature  | architecture, backend, docs      | done        |
| [TKT-054](TKT-054-graceful-shutdown-panic-recovery.md)   | Graceful shutdown + panic recovery                                          | feature  | backend, architecture, devops    | done        |
| [TKT-055](TKT-055-seaweedfs-infra.md)                    | SeaweedFS object-storage infra deployment                                   | feature  | devops, architecture, docs       | done        |
| [TKT-056](TKT-056-seaweedfs-volume-permissions.md)       | SeaweedFS CrashLoop — data-dir mounts + ownership                           | bugfix   | devops                           | in-progress |
| [TKT-057](TKT-057-loco-signal-runtime.md)                | Use Loco web framework for the signal runtime                               | feature  | architecture, backend            | done        |
| [TKT-058](TKT-058-shared-proto-contracts.md)             | Shared protobuf contracts with per-runtime codegen                          | feature  | architecture, backend, devops    | done        |
| [TKT-059](TKT-059-gateway-http-grpc-server.md)           | Gateway HTTP+gRPC server                                                    | feature  | architecture, backend            | done        |
| [TKT-060](TKT-060-ai-http-grpc-server.md)                | AI HTTP+gRPC server                                                         | feature  | architecture, backend            | done        |
| [TKT-061](TKT-061-ops-http-grpc-server.md)               | Ops HTTP+gRPC server                                                        | feature  | architecture, backend            | done        |
| [TKT-062](TKT-062-ai-grpc-server-coverage.md)            | AI server grpc_server.py coverage improvement                               | patch    | backend, testing                 | open        |
| [TKT-070](TKT-070-OPAUTH-full-layer.md)                  | Full OPAQUE Auth Layer End-to-End                                           | feature  | backend, security, frontend      | in-progress |
| [TKT-071](TKT-071-tilt-down-data-survival.md)            | Tilt-down data survival — PVCs out of Tilt management                       | bugfix   | devops, database, backend        | in-progress |
| [TKT-072](TKT-072-openbao-init-once.md)                  | OpenBao init-once — persistent raft + init/unseal ceremony                  | feature  | devops, security, backend        | in-progress |
| [TKT-073](TKT-073-production-openbao-deployment.md)      | Production OpenBao deployment — CMD override for prod mode                  | feature  | devops, production, openbao      | done        |
| [TKT-074](TKT-074-local-iac-stack.md)                    | Suggest local IaC stack                                                     | research | devops, architecture, docs       | done        |
| [TKT-075](TKT-075-design-patterns-doc.md)                | Document adoptable system architecture design patterns                      | docs     | architecture, docs               | done        |
| [TKT-076](TKT-076-onion-clean-architecture.md)           | Evaluate onion / clean architecture adoption                                | research | architecture, backend, docs      | done        |
| [TKT-077](TKT-077-signal-loco-boilerplate.md)            | Signal Loco boilerplate pattern refactoring                                 | refactor | backend, architecture            | done        |
| [TKT-078](TKT-078-tower-resilience-replace.md)           | Replace backoff + governor with tower-resilience in signal                  | research | backend, architecture            | done        |
| [TKT-079](TKT-079-signal-drop-unused-deps.md)            | Drop unused backoff + governor from signal manifest                         | patch    | backend                          | done        |
| [TKT-080](TKT-080-bootstrap-credential.md)               | Bootstrap registration-session credential (mint + forward)                  | feature  | backend, security                | done        |
| [TKT-081](TKT-081-journey-transport.md)                  | Core TenantJourney transport (gRPC handlers + store)                        | feature  | backend                          | done        |
| [TKT-082](TKT-082-b1-grant-cli.md)                       | b1 grant CLI in cmd/admin                                                   | feature  | backend, security                | done        |
| [TKT-083](TKT-083-b1-admin-runbook.md)                   | b1 admin bootstrap runbook                                                  | docs     | docs, security                   | done        |
| [TKT-084](TKT-084-bun-adapter.md)                        | Bun adapter for journey stores (durable replacement for memstore)           | feature  | backend, database, durability    | in-progress |
| [TKT-085](TKT-085-host-restart-data-survival.md)         | Host-restart dev DB survival — k3d + local-path persistence                 | bugfix   | devops, database, backend        | done        |
| [TKT-086](TKT-086-auto-migrate-file-spam.md)             | Core dev AutoMigrate spams `*_public_auto` SQL files into repo              | bugfix   | backend, database, dx            | done        |
| [TKT-087](TKT-087-temporal-namespace-stall.md)           | Tenant provisioning journey stalls at Temporal namespace registration       | bugfix   | backend, devops, dx              | in-progress |
| [TKT-088](TKT-088-journey-continuation.md)               | Continue previous tenant journeys with a fresh credential (same user)       | feature  | backend, security                | in-progress |
| [TKT-089](TKT-089-openbao-https.md)                      | Core dials OpenBao over plaintext HTTP; dev listener is HTTPS-only          | bugfix   | backend, devops                  | in-progress |
| [TKT-090](TKT-090-tenant-tables.md)                      | Provisioned tenant schemas contain no tables (`EnsureTenantSchema` unwired) | bugfix   | backend, database                | in-progress |
| [TKT-091](TKT-091-valkey-tls-provision.md)               | Valkey provision dials RESP over HTTP; listener is TLS 6380                 | bugfix   | backend, devops                  | done        |
| [TKT-092](TKT-092-admin-ops-onboarding-mockups.md)       | Admin/Ops onboarding UI mockups                                             | feature  | frontend, ux, onboarding, docs   | in-progress |
| [TKT-093](TKT-093-marketplace-settlement-model.md)       | Marketplace settlement model design — tenant charge + provider compensation | docs     | architecture, backend, docs      | open        |
| [TKT-094](TKT-094-valkey-health-tls.md)                  | Valkey health probe dials plaintext at TLS 6380 (AUTH EOF)                  | bugfix   | backend, devops                  | in-progress |
| [TKT-095](TKT-095-certgen-idempotent.md)                 | generate-certs.sh regenerates dev CA on every setup-local run               | bugfix   | devops, dx                       | done        |
| [TKT-096](TKT-096-front-door-mockups.md)                 | Product front door / main entrypoint mockups                                | feature  | frontend, ux, docs               | done        |
| [TKT-097](TKT-097-front-door-plain-language.md)          | Front-door copy: canonical terms, no tech jargon                            | patch    | frontend, ux, docs               | done        |
| [TKT-098](TKT-098-model-glossary-docs.md)                | Independent model reference + product glossary                              | docs     | architecture, docs               | done        |
| [TKT-099](TKT-099-noop-email-sender.md)                  | Noop email sender (console print) behind interface                          | feature  | backend                          | done        |
| [TKT-100](TKT-100-email-sub-login.md)                    | Login broken: email forms vs UUID-only mint                                 | bugfix   | backend, security                | done        |
| [TKT-101](TKT-101-customer-login-notfound.md)            | Regular user login fails at GetRecord not-found                             | bugfix   | backend, security                | in-progress |
| [TKT-102](TKT-102-enrollment-completion.md)              | Enrollment: scope + membership + record per audience                        | feature  | backend, security                | done        |
| [TKT-103](TKT-103-vertical-policy-approval.md)           | Vertical-keyed entry policy + approval workflow                             | feature  | backend, frontend                | open        |
| [TKT-104](TKT-104-enrollment-wiring.md)                  | Wire enrollment unit into live register/login path                          | feature  | backend, security                | done        |
| [TKT-105](TKT-105-search-pipeline-model.md)              | Full AI search pipeline architecture model                                  | docs     | architecture, docs               | done        |
| [TKT-106](TKT-106-search-pipeline-implementation.md)     | Full AI search pipeline implementation (phased, client-first)               | feature  | backend, frontend, security      | draft       |
| [TKT-106a](TKT-106a-client-pipeline.md)                  | Client-side pipeline (on-device PII filter + intent parser + embedder)      | feature  | frontend, security               | draft       |
| [TKT-106b](TKT-106b-server-semantic-retrieval.md)        | Server-side semantic retrieval (pgvector ANN)                               | feature  | backend, security                | draft       |
| [TKT-106c](TKT-106c-availability-search-engine.md)       | Availability search engine (server-side slot matching)                      | feature  | backend                          | draft       |
| [TKT-106d](TKT-106d-graph-relation-enrichment.md)        | Graph/relation enrichment (tenant-scoped Apache AGE)                        | feature  | backend, security                | draft       |
| [TKT-106e](TKT-106e-rubric-ranking-composition.md)       | Rubric ranking composition (pure Go engine)                                 | feature  | backend                          | draft       |
| [TKT-106f](TKT-106f-observability-audit.md)              | Observability + audit + encrypted result delivery                           | feature  | backend, devops, security        | draft       |
| [TKT-106g](TKT-106g-e2e-integration.md)                  | End-to-end integration + live proof (search pipeline)                       | feature  | backend, frontend, security      | draft       |
| [TKT-106h](TKT-106h-search-db-schema.md)                 | Database schema for search pipeline (pgvector + availability + refs)        | feature  | backend, database                | draft       |
| [TKT-106i](TKT-106i-benchmark-spike.md)                  | Benchmark spike — embedding similarity intent accuracy + 5s threshold       | research | research, backend, frontend      | open        |
| [TKT-107](TKT-107-auth-flow-browser-tests.md)            | Auth flow browser tests (login + register)                                  | feature  | frontend, testing, security      | open        |
| [TKT-108](TKT-108-serenity-wasm-integration-test.md)     | Serenity opaque WASM client integration test                                | feature  | frontend, testing, security      | in-progress |
| [TKT-109](TKT-109-how-to-run-tests.md)                   | How to run tests guide (unit, e2e, per-runtime, nx)                         | docs     | docs, dx                         | done        |
| [TKT-110](TKT-110-spike-finishlogin-undefined.md)        | OPAQUE `finishLogin` returns `undefined` for spike handshake                | bugfix   | frontend, security, backend      | done        |
| [TKT-111](TKT-111-spike-hermetic-dummy-opaque.md)        | Isolate `spike-e2e.spec.ts` onto dummy OPAQUE server (in-memory store)      | feature  | frontend, testing, security      | closed      |
| [TKT-112](TKT-112-login-redirect-dashboard.md)           | Login succeeds but app stays on `/auth/login` instead of redirecting        | bugfix   | frontend, security, testing      | done        |
| [TKT-113](TKT-113-auth-validate-fresh-token.md)          | Gateway validate 401 `invalid_or_expired` for fresh login tokens (dev)      | bugfix   | backend, security, testing       | done        |
| [TKT-114](TKT-114-public-sub-uuid.md)                    | Evaluate user-id-as-`sub` vs dedicated public-sub UUID                      | research | security, architecture, database | done        |
| [TKT-115](TKT-115-dashboard-refresh-session.md)          | Dashboard refresh loses session (`No authentication token found`)           | bugfix   | frontend, security, testing      | done        |
| [TKT-116](TKT-116-tailwind-theming.md)                   | Fix theming so layouts/pages use Tailwind CSS + design tokens               | refactor | frontend                         | done        |
| [TKT-117](TKT-117-browser-runnable-llm-research.md)      | Browser-runnable LLM models — research findings                             | research | research, frontend, docs         | in-progress |
| [TKT-118](TKT-118-gateway-ts-errors.md)                  | Fix gateway TypeScript errors (38 errors, tsc --noEmit)                     | bugfix   | backend, dx                      | closed      |
| [TKT-119](TKT-119-gateway-nestjs-idiomatic.md)           | Gateway idiomatic NestJS microservices conversion                           | refactor | backend, architecture            | done        |
| [TKT-120](TKT-120-parser-tz-time-iso.md)                 | Parser timezone/time/date_time normalization                                | feature  | frontend                         | qa          |
| [TKT-121](TKT-121-country-browser-fallback.md)           | Country browser fallback                                                    | feature  | frontend                         | open        |
| [TKT-122](TKT-122-audience-expert-false-positive.md)     | Audience false positive — "expert" matches professionals                    | bugfix   | frontend                         | qa          |
| [TKT-123](TKT-123-price-urgency-subject-defaults.md)     | Price text, urgency normalization, and subject required field               | feature  | frontend                         | open        |
| [TKT-124](TKT-124-l2-tenant-root-key.md)                 | L2 — Tenant Root Key (TRK) infrastructure                                   | feature  | backend, security                | done        |
| [TKT-125](TKT-125-l1-client-root-key-booking-pii.md)     | L1 — Client Root Key (CRK) and booking PII blinding                         | feature  | frontend, security, backend      | draft       |
| [TKT-126](TKT-126-audit-trail.md)                        | Audit trail implementation                                                  | feature  | backend, security                | in-progress |
| [TKT-127](TKT-127-pii-at-rest-restructure.md)            | PII-at-rest data model restructuring (Phase 1: Architecture)                | feature  | backend, security, database      | in-progress |
| [TKT-128](TKT-128-pii-at-rest-impl.md)                   | PII-at-rest data model restructuring (Phase 2: Implementation)              | feature  | backend, security, database      | in-progress |
| [TKT-129](TKT-129-rls-enforcement.md)                    | Row-Level Security (RLS) enforcement on global tables                       | feature  | backend, security, database      | in-progress |
| [TKT-130](TKT-130-provider-consumer-signup-fields.md)    | Provider/Consumer signup fields — what to collect at signup                 | docs     | docs, frontend, architecture     | done        |
| [TKT-131](TKT-131-signup-pii-age-brackets.md)            | Signup docs — PII inventory + age-bracket collection approach               | docs     | docs, security, frontend         | done        |
| [TKT-132](TKT-132-compliance-readiness-research.md)      | Regulatory compliance research + prod-hardening readiness                   | research | research, security, docs         | done        |
| [TKT-133](TKT-133-signal-readonly-openbao.md)            | Signal readonly OpenBao access via the openbao crate                        | feature  | backend, security                | in-progress |
| [TKT-134](TKT-134-ports-doc-audit.md)                    | Ports doc audit — reconcile ports.md with reality                           | docs     | docs, devops                     | done        |
| [TKT-135](TKT-135-opaque-enrollment-regression.md)       | OPAQUE enrollment regression — why signup no longer completes               | bugfix   | backend, security                | in-progress |
| [TKT-136](TKT-136-openbao-pvc-shrink.md)                 | Fix openbao-data PVC shrink forbidden error (align manifest to live 10Gi)   | bugfix   | devops                           | done        |
| [TKT-137](TKT-137-temporal-namespace-idempotent.md)      | Make temporal-namespace-setup Job idempotent and re-runnable                | bugfix   | devops                           | done        |
| [TKT-138](TKT-138-transit-assertion-key.md)              | Core-owned Transit assertion key; Signal fetches on demand                  | feature  | backend, security                | in-progress |
| [TKT-139](TKT-139-switch-plaintext-legacy.md)            | Switch plaintext legacy fields to blind indexes                             | patch    | backend, security                | open        |
| [TKT-140](TKT-140-resilience-all-runtimes.md)            | Resilience layer — all runtimes                                             | feature  | backend, devops, architecture    | draft       |
| [TKT-141](TKT-141-tenant-isolated-identity.md)           | Tenant-isolated identity — enroll per tenant, no shared users               | feature  | architecture, security, backend  | draft       |
| [TKT-142](TKT-142-availability-schema-reconciliation.md) | Availability schema reconciliation (blocks vs JSONB vs overrides)           | feature  | database, backend, design        | done        |
| [TKT-143](TKT-143-booking-audit-emitters.md)             | Booking-lifecycle audit emitters (per-transition matrix + denial audits)    | feature  | backend, security, design        | draft       |
| [TKT-144](TKT-144-booking-notification-channel.md)       | Booking notification channel (transport pin + template allowlist)           | feature  | backend, security, design        | draft       |
| [TKT-145](TKT-145-booking-config-authz.md)               | Booking config authZ (writer matrix + reason readers + mass-assignment)     | feature  | backend, security, design        | done        |
| [TKT-146](TKT-146-booking-retention-matrix.md)           | Booking retention matrix (owners + windows + deletion attestation)          | feature  | database, security, design       | in-progress |
| [TKT-147](TKT-147-availability-query-hardening.md)       | Availability query hardening (rate-limit + pagination + no bulk export)     | feature  | backend, security, design        | done        |
| [TKT-148](TKT-148-pk-type-template-sweep.md)             | PK-type + template-sync sweep (UUID vs TEXT convergence + model≡SQL gate)   | patch    | database, backend, design        | open        |
| [TKT-149](TKT-149-availability-ddl-build.md)             | Availability DDL build (migration SQL + model sync)                         | feature  | database, backend                | done        |
| [TKT-150](TKT-150-audit-emitter-wiring.md)               | Audit emitter wiring (TKT-126 sink + tests)                                 | feature  | backend, security                | draft       |
| [TKT-151](TKT-151-notification-transport-build.md)       | Notification transport build (sender + fail-closed + unlinkability)         | feature  | backend, security                | draft       |
| [TKT-152](TKT-152-config-authz-enforcement.md)           | Config authZ enforcement (enforcement + negative tests)                     | feature  | backend, security                | done        |
| [TKT-153](TKT-153-query-hardening-build.md)              | Query hardening build (rate-limit + caps + export refusal)                  | feature  | backend, security                | open        |
| [TKT-154](TKT-154-pk-sweep-execution.md)                 | PK sweep execution (type changes + model≡SQL gate)                          | patch    | database, backend                | draft       |
| [TKT-155](TKT-155-client-surface.md)                     | Client surface for the scheduling engine (parent)                           | feature  | frontend                         | draft       |
| [TKT-155a](TKT-155a-provider-schedule-console.md)        | Provider schedule console (client surface 155a)                             | feature  | frontend                         | draft       |
| [TKT-155b](TKT-155b-consumer-booking-ux.md)              | Consumer booking UX (client surface 155b)                                   | feature  | frontend                         | draft       |
| [TKT-155c](TKT-155c-client-contracts.md)                 | Client contracts — idempotency + timezone discipline (155c, shared)         | feature  | frontend, security               | draft       |
| [TKT-155d](TKT-155d-notifications-e2e.md)                | Notifications display + booking e2e (client surface 155d)                   | feature  | frontend, testing                | draft       |
| [TKT-156](TKT-156-payment-live-money-movement.md)        | Live money movement on Stripe (parent)                                      | feature  | backend, security                | draft       |
| [TKT-156a](TKT-156a-payment-port-devfake.md)             | Payment port + deterministic dev-fake                                       | feature  | backend, security                | draft       |
| [TKT-156b](TKT-156b-stripe-adapter-live.md)              | Stripe adapter live (testmode)                                              | feature  | backend, security                | draft       |
| [TKT-156c](TKT-156c-cutover-decommission.md)             | Payments cutover + dev-fake decommission                                    | feature  | backend, devops                  | draft       |
| [TKT-157](TKT-157-multiparty-ready-schema-seams.md)      | Multiparty-ready schema seams (participants, capacity, per-peer)            | feature  | database, backend                | draft       |
| [TKT-158](TKT-158-booking-reschedule.md)                 | Booking reschedule (one-time atomic move, last engine phase)                | feature  | backend                          | draft       |
| [TKT-159](TKT-159-db-schema-erd.md)                      | DB schema ERD (Mermaid) + maintenance rule                                  | docs     | database, docs                   | done        |
| [TKT-160](TKT-160-db-seeder-cli.md)                      | DB seeder/faker CLI command                                                 | feature  | backend, dx                      | done        |
| [TKT-161](TKT-161-relogin-after-expiry.md)               | Re-login fails for existing user after JWT expiry                           | bugfix   | backend, security                | in-progress |
| [TKT-162](TKT-162-signal-setup-durability.md)            | Durable Signal OPAQUE ServerSetup (restart-safe re-login)                   | feature  | backend, security                | in-progress |
| [TKT-163](TKT-163-pooled-valkey-client.md)               | Pooled Valkey client (`internal/cache/`)                                    | feature  | backend                          | done        |
| [TKT-164](TKT-164-slot-duration-floor.md)                | `slot_duration_minutes` floor (5-min provider scale bound)                  | feature  | backend                          | draft       |
| [TKT-165](TKT-165-fraud-ip-velocity.md)                  | Authenticated-IP velocity fraud signal (Sybil follow-up)                    | feature  | backend, security                | draft       |
| [TKT-166](TKT-166-valkey-client-license-spike.md)        | Valkey Go client selection (license-first spike, blocks TKT-163)            | research | research, backend                | done        |
| [TKT-167](TKT-167-form-api-input-validation.md)          | Form and API input validation                                               | feature  | backend, frontend, security      | draft       |
| [TKT-168](TKT-168-client-state-management.md)            | TanStack Query and Zustand client state management                          | feature  | frontend, security, architecture | draft       |
| [TKT-169](TKT-169-valkey-env-helper.md)                  | Shared Valkey env/credential resolution helper                              | patch    | backend, security                | done        |
| [TKT-170](TKT-170-adr022-socketio-amendment.md)          | ADR-022 amendment — socket.io signaling adoption                            | docs     | architecture, backend            | draft       |
