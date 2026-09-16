# Tickets index

Tracking for `docs/tickets/`. Filename format: `TKT-NNN-<short-slug>.md` (NNN = zero-padded, sequential by creation). Status lifecycle: `draft` → `open` → `in-progress` → `qa` → `done`, or `closed` (canceled, superseded by another ticket, or merged — always record why). Detail lives in the ticket file; the Supervisor updates this index when a ticket opens or closes.

Tags use a shared area vocabulary (max 3 per ticket, most-specific first): `architecture`, `backend`, `frontend`, `database`, `devops`, `security`, `crypto`, `research`, `process`, `docs`, `dx`, `vision`. Tickets carry them in a `- **Tags:**` header line; this table mirrors them.

| Ticket                                                  | Title                                                                       | Type     | Tags                             | Status      |
| ------------------------------------------------------- | --------------------------------------------------------------------------- | -------- | -------------------------------- | ----------- |
| [TKT-001](TKT-001-commit-lint-setup.md)                 | Setup git commit lints and message formatting                               | feature  | dx, process                      | done        |
| [TKT-002](TKT-002-research-team.md)                     | Add research team + backend/frontend dev agents                             | feature  | process, research                | done        |
| [TKT-003](TKT-003-read-txt-vision-principles.md)        | Update read.txt with agreed privacy principles                              | docs     | docs, vision, security           | done        |
| [TKT-004](TKT-004-crypto-layers-doc.md)                 | Official crypto-layers doc for agents                                       | docs     | crypto, security, docs           | done        |
| [TKT-005](TKT-005-platform-architecture-design.md)      | Platform architecture and design docs                                       | docs     | architecture, docs               | done        |
| [TKT-006](TKT-006-testing-agents.md)                    | Testing agents for backend/frontend teams                                   | feature  | process                          | done        |
| [TKT-007](TKT-007-architecture-diagram-tech-stacks.md)  | Architecture diagram + recommended tech stacks                              | docs     | architecture, docs               | done        |
| [TKT-008](TKT-008-adopt-temporal.md)                    | Adopt Temporal for durable workflows                                        | docs     | architecture, docs               | done        |
| [TKT-009](TKT-009-auth-design.md)                       | Auth design OPAQUE-first, passkeys-next                                     | docs     | architecture, security, docs     | done        |
| [TKT-010](TKT-010-license-policy.md)                    | License-first policy with registry                                          | docs     | process, docs                    | done        |
| [TKT-011](TKT-011-consumer-discovery-pipeline.md)       | Consumer-discovery pipeline design                                          | docs     | architecture, security, docs     | done        |
| [TKT-012](TKT-012-scaffold-runtimes.md)                 | Scaffold runtimes (Go, Python, Rust, NestJS, .NET)                          | feature  | devops, backend, dx              | draft       |
| [TKT-013](TKT-013-module-subsystem.md)                  | Module subsystem structure                                                  | feature  | architecture, backend, devops    | draft       |
| [TKT-014](TKT-014-local-infra-cluster.md)               | Local infra cluster (k3d, Docker Compose)                                   | feature  | devops, infrastructure           | done        |
| [TKT-015](TKT-015-waiver-agpl-observability.md)         | AGPL waiver for Grafana/Loki observability stack                            | research | license, observability, waiver   | draft       |
| [TKT-016](TKT-016-core-dual-mode-cli.md)                | Core dual-mode HTTP+gRPC CLI                                                | feature  | runtime, core, dev-tooling       | superseded  |
| [TKT-017](TKT-017-core-grpc-server.md)                  | Core gRPC server with health checks                                         | feature  | runtime, core, grpc              | in-progress |
| [TKT-018](TKT-018-split-core-cmd.md)                    | Split core into cmd/core, cmd/migrate, cmd/admin                            | refactor | runtime, core, project-layout    | done        |
| [TKT-019](TKT-019-air-live-reload.md)                   | Air live-reload for core dev                                                | feature  | dev-tooling, core, dx            | done        |
| [TKT-020](TKT-020-delve-debugger.md)                    | Delve debugger support for core                                             | feature  | dev-tooling, core, dx, debugger  | done        |
| [TKT-021](TKT-021-test-suite.md)                        | Test suite for core (unit tests)                                            | feature  | testing, core, ci                | done        |
| [TKT-022](TKT-022-booking-scheduling-engine.md)         | Booking and scheduling engine ADR                                           | feature  | backend, database, workflow      | done        |
| [TKT-023](TKT-023-reliability-resilience-durability.md) | Reliability, resilience, durability doc                                     | docs     | architecture, backend, devops    | done        |
| [TKT-024](TKT-024-architecture-doc.md)                  | Architecture overview doc                                                   | docs     | architecture, docs               | done        |
| [TKT-025](TKT-025-caching-design.md)                    | Caching design doc                                                          | docs     | architecture, backend            | done        |
| [TKT-026](TKT-026-bun-migration-runner.md)              | Migration system — core CLI diffs and versioning                            | feature  | backend, database, dev-tooling   | in-progress |
| [TKT-027](TKT-027-cli-tests.md)                         | CLI command tests for cmd/migrate and cmd/admin                             | feature  | testing, core, ci, dx            | done        |
| [TKT-028](TKT-028-hexagonal-architecture.md)            | Should we adopt hexagonal architecture?                                     | research | architecture, research, docs     | done        |
| [TKT-029](TKT-029-key-hierarchy-auth-review.md)         | Key hierarchy for auth review                                               | research | security, architecture, crypto   | done        |
| [TKT-030](TKT-030-setup-local-helm-repos.md)            | Fix setup-local missing nats/openbao helm repos                             | bugfix   | devops, dx                       | done        |
| [TKT-031](TKT-031-tilt-managed-dev.md)                  | Dev servers run via Tilt infra mode                                         | feature  | devops, dx                       | done        |
| [TKT-032](TKT-032-tilt-in-setup-local.md)               | Wrap Tilt invocation in setup-local                                         | feature  | devops, dx                       | done        |
| [TKT-033](TKT-033-infra-only-setup.md)                  | setup-local infra-only mode for native dev                                  | feature  | devops, dx                       | done        |
| [TKT-034](TKT-034-valkey-helm-repo.md)                  | Fix silent valkey helm repo failure in setup-local                          | bugfix   | devops, dx                       | done        |
| [TKT-035](TKT-035-tilt-always-modes.md)                 | Local dev always via Tilt, with or without infra                            | feature  | devops, dx                       | done        |
| [TKT-036](TKT-036-valkey-stale-repo.md)                 | Valkey repo still missing on real run (stale state)                         | bugfix   | devops, dx                       | done        |
| [TKT-038](TKT-038-helmfree-dev-infra.md)                | Helm-free dev infra via Kustomize                                           | feature  | devops, dx                       | done        |
| [TKT-039](TKT-039-skip-existing-cluster.md)             | setup-local skips existing cluster instead of deleting                      | bugfix   | devops, dx                       | done        |
| [TKT-040](TKT-040-adopt-helm-workloads.md)              | Adopt (not replace) Helm-created workloads                                  | bugfix   | devops, dx                       | done        |
| [TKT-041](TKT-041-tls-infra.md)                         | Add TLS to all infra services (postgres,nats,valkey,openbao)                | feature  | devops                           | in-progress |
| [TKT-042](TKT-042-pgadmin-dev.md)                       | Add pgAdmin 4 to dev infrastructure                                         | feature  | devops                           | done        |
| [TKT-043](TKT-043-temporal-dev.md)                      | Deploy Temporal + Web UI (HTTPS) to dev infra                               | feature  | devops                           | done        |
| [TKT-044](TKT-044-onboarding-ux.md)                     | Onboarding UX mockups — Tenant/Provider/Client journeys                     | feature  | frontend, ux, onboarding         | done        |
| [TKT-045](TKT-045-auth-login-pages.md)                  | Auth/login pages — design and mockups                                       | feature  | frontend, ux, security           | done        |
| [TKT-046](TKT-046-cta-button-labels.md)                 | Dual-tenant CTA model — landing page + onboarding CTAs                      | feature  | frontend, ux, docs               | done        |
| [TKT-047](TKT-047-subdomain-provisioning-design.md)     | ADR-011 subdomain provisioning design update                                | docs     | architecture, backend, docs      | done        |
| [TKT-048](TKT-048-subdomain-provisioning-cli.md)        | CLI subdomain provisioning                                                  | feature  | backend, devops                  | done        |
| [TKT-049](TKT-049-tenant-journey-impl.md)               | Tenant journey implementation — wizard + provisioning wiring                | feature  | frontend, backend                | done        |
| [TKT-050](TKT-050-provider-journey-impl.md)             | Provider journey implementation — invite accept + profile + availability    | feature  | frontend, backend                | draft       |
| [TKT-051](TKT-051-client-journey-impl.md)               | Client journey implementation — signup + discovery + first booking          | feature  | frontend, backend                | draft       |
| [TKT-052](TKT-052-rbac-rls-implementation.md)           | RBAC + RLS implementation                                                   | feature  | backend, security                | in-progress |
| [TKT-053](TKT-053-hexagonal-rollout.md)                 | Hexagonal rollout (incremental, membership context)                         | feature  | architecture, backend, docs      | done        |
| [TKT-054](TKT-054-graceful-shutdown-panic-recovery.md)  | Graceful shutdown + panic recovery                                          | feature  | backend, architecture, devops    | done        |
| [TKT-055](TKT-055-seaweedfs-infra.md)                   | SeaweedFS object-storage infra deployment                                   | feature  | devops, architecture, docs       | done        |
| [TKT-056](TKT-056-seaweedfs-volume-permissions.md)      | SeaweedFS CrashLoop — data-dir mounts + ownership                           | bugfix   | devops                           | in-progress |
| [TKT-057](TKT-057-loco-signal-runtime.md)               | Use Loco web framework for the signal runtime                               | feature  | architecture, backend            | done        |
| [TKT-058](TKT-058-shared-proto-contracts.md)            | Shared protobuf contracts with per-runtime codegen                          | feature  | architecture, backend, devops    | done        |
| [TKT-059](TKT-059-gateway-http-grpc-server.md)          | Gateway HTTP+gRPC server                                                    | feature  | architecture, backend            | done        |
| [TKT-060](TKT-060-ai-http-grpc-server.md)               | AI HTTP+gRPC server                                                         | feature  | architecture, backend            | done        |
| [TKT-061](TKT-061-ops-http-grpc-server.md)              | Ops HTTP+gRPC server                                                        | feature  | architecture, backend            | done        |
| [TKT-062](TKT-062-ai-grpc-server-coverage.md)           | AI server grpc_server.py coverage improvement                               | patch    | backend, testing                 | open        |
| [TKT-070](TKT-070-OPAUTH-full-layer.md)                 | Full OPAQUE Auth Layer End-to-End                                           | feature  | backend, security, frontend      | in-progress |
| [TKT-073](TKT-073-production-openbao-deployment.md)     | Production OpenBao deployment — CMD override for prod mode                  | feature  | devops, production, openbao      | done        |
| [TKT-074](TKT-074-local-iac-stack.md)                   | Suggest local IaC stack                                                     | research | devops, architecture, docs       | done        |
| [TKT-075](TKT-075-design-patterns-doc.md)               | Document adoptable system architecture design patterns                      | docs     | architecture, docs               | done        |
| [TKT-076](TKT-076-onion-clean-architecture.md)          | Evaluate onion / clean architecture adoption                                | research | architecture, backend, docs      | done        |
| [TKT-077](TKT-077-signal-loco-boilerplate.md)           | Signal Loco boilerplate pattern refactoring                                 | refactor | backend, architecture            | done        |
| [TKT-078](TKT-078-tower-resilience-replace.md)          | Replace backoff + governor with tower-resilience in signal                  | research | backend, architecture            | done        |
| [TKT-079](TKT-079-signal-drop-unused-deps.md)           | Drop unused backoff + governor from signal manifest                         | patch    | backend                          | done        |
| [TKT-080](TKT-080-bootstrap-credential.md)              | Bootstrap registration-session credential (mint + forward)                  | feature  | backend, security                | done        |
| [TKT-081](TKT-081-journey-transport.md)                 | Core TenantJourney transport (gRPC handlers + store)                        | feature  | backend                          | done        |
| [TKT-082](TKT-082-b1-grant-cli.md)                      | b1 grant CLI in cmd/admin                                                   | feature  | backend, security                | done        |
| [TKT-085](TKT-085-host-restart-data-survival.md)        | Host-restart dev DB survival — k3d + local-path persistence                 | bugfix   | devops, database, backend        | done        |
| [TKT-086](TKT-086-auto-migrate-file-spam.md)            | Core dev AutoMigrate spams `*_public_auto` SQL files into repo              | bugfix   | backend, database, dx            | done        |
| [TKT-087](TKT-087-temporal-namespace-stall.md)          | Tenant provisioning journey stalls at Temporal namespace registration       | bugfix   | backend, devops, dx              | in-progress |
| [TKT-088](TKT-088-journey-continuation.md)              | Continue previous tenant journeys with a fresh credential (same user)       | feature  | backend, security                | in-progress |
| [TKT-089](TKT-089-openbao-https.md)                     | Core dials OpenBao over plaintext HTTP; dev listener is HTTPS-only          | bugfix   | backend, devops                  | in-progress |
| [TKT-090](TKT-090-tenant-tables.md)                     | Provisioned tenant schemas contain no tables (`EnsureTenantSchema` unwired) | bugfix   | backend, database                | in-progress |
| [TKT-091](TKT-091-valkey-tls-provision.md)              | Valkey provision dials RESP over HTTP; listener is TLS 6380                 | bugfix   | backend, devops                  | done        |
| [TKT-093](TKT-093-marketplace-settlement-model.md)      | Marketplace settlement model design — tenant charge + provider compensation | docs     | architecture, backend, docs      | open        |
| [TKT-094](TKT-094-valkey-health-tls.md)                 | Valkey health probe dials plaintext at TLS 6380 (AUTH EOF)                  | bugfix   | backend, devops                  | in-progress |
| [TKT-095](TKT-095-certgen-idempotent.md)                | generate-certs.sh regenerates dev CA on every setup-local run               | bugfix   | devops, dx                       | done        |
| [TKT-096](TKT-096-front-door-mockups.md)                | Product front door / main entrypoint mockups                                | feature  | frontend, ux, docs               | done        |
| [TKT-097](TKT-097-front-door-plain-language.md)         | Front-door copy: canonical terms, no tech jargon                            | patch    | frontend, ux, docs               | done        |
| [TKT-098](TKT-098-model-glossary-docs.md)               | Independent model reference + product glossary                              | docs     | architecture, docs               | done        |
| [TKT-099](TKT-099-noop-email-sender.md)                 | Noop email sender (console print) behind interface                          | feature  | backend                          | done        |
| [TKT-100](TKT-100-email-sub-login.md)                   | Login broken: email forms vs UUID-only mint                                 | bugfix   | backend, security                | done        |
| [TKT-101](TKT-101-customer-login-notfound.md)           | Regular user login fails at GetRecord not-found                             | bugfix   | backend, security                | in-progress |
| [TKT-102](TKT-102-enrollment-completion.md)             | Enrollment: scope + membership + record per audience                        | feature  | backend, security                | done        |
| [TKT-103](TKT-103-vertical-policy-approval.md)          | Vertical-keyed entry policy + approval workflow                             | feature  | backend, frontend                | open        |
| [TKT-104](TKT-104-enrollment-wiring.md)                 | Wire enrollment unit into live register/login path                          | feature  | backend, security                | done        |
| [TKT-105](TKT-105-search-pipeline-model.md)             | Full AI search pipeline architecture model                                  | docs     | architecture, docs               | done        |
| [TKT-106](TKT-106-search-pipeline-implementation.md)    | Full AI search pipeline implementation (phased, client-first)               | feature  | backend, frontend, security      | draft       |
| [TKT-106a](TKT-106a-client-pipeline.md)                 | Client-side pipeline (on-device PII filter + intent parser + embedder)      | feature  | frontend, security               | draft       |
| [TKT-106b](TKT-106b-server-semantic-retrieval.md)       | Server-side semantic retrieval (pgvector ANN)                               | feature  | backend, security                | draft       |
| [TKT-106c](TKT-106c-availability-search-engine.md)      | Availability search engine (server-side slot matching)                      | feature  | backend                          | draft       |
| [TKT-106d](TKT-106d-graph-relation-enrichment.md)       | Graph/relation enrichment (tenant-scoped Apache AGE)                        | feature  | backend, security                | draft       |
| [TKT-106e](TKT-106e-rubric-ranking-composition.md)      | Rubric ranking composition (pure Go engine)                                 | feature  | backend                          | draft       |
| [TKT-106f](TKT-106f-observability-audit.md)             | Observability + audit + encrypted result delivery                           | feature  | backend, devops, security        | draft       |
| [TKT-106g](TKT-106g-e2e-integration.md)                 | End-to-end integration + live proof (search pipeline)                       | feature  | backend, frontend, security      | draft       |
| [TKT-106h](TKT-106h-search-db-schema.md)                | Database schema for search pipeline (pgvector + availability + refs)        | feature  | backend, database                | draft       |
| [TKT-106i](TKT-106i-benchmark-spike.md)                 | Benchmark spike — embedding similarity intent accuracy + 5s threshold       | research | research, backend, frontend      | open        |
| [TKT-109](TKT-109-how-to-run-tests.md)                  | How to run tests guide (unit, e2e, per-runtime, nx)                         | docs     | docs, dx                         | done        |
| [TKT-110](TKT-110-spike-finishlogin-undefined.md)       | OPAQUE `finishLogin` returns `undefined` for spike handshake                | bugfix   | frontend, security, backend      | done        |
| [TKT-111](TKT-111-spike-hermetic-dummy-opaque.md)       | Isolate `spike-e2e.spec.ts` onto dummy OPAQUE server (in-memory store)      | feature  | frontend, testing, security      | closed      |
| [TKT-112](TKT-112-login-redirect-dashboard.md)          | Login succeeds but app stays on `/auth/login` instead of redirecting        | bugfix   | frontend, security, testing      | done        |
| [TKT-113](TKT-113-auth-validate-fresh-token.md)         | Gateway validate 401 `invalid_or_expired` for fresh login tokens (dev)      | bugfix   | backend, security, testing       | done        |
| [TKT-114](TKT-114-public-sub-uuid.md)                   | Evaluate user-id-as-`sub` vs dedicated public-sub UUID                      | research | security, architecture, database | done        |
| [TKT-115](TKT-115-dashboard-refresh-session.md)         | Dashboard refresh loses session (`No authentication token found`)           | bugfix   | frontend, security, testing      | done        |
| [TKT-116](TKT-116-tailwind-theming.md)                  | Fix theming so layouts/pages use Tailwind CSS + design tokens               | refactor | frontend                         | done        |
