# Csprng

_Book the expert. Keep the secret._

## Short description

CSPRNG is a white-labeled, multi-tenant, privacy-first B2B2C platform for live 1-1 sessions: a B1 platform owner hosts branded marketplaces for B2 tenants, C-side providers (consultants, tutors, recruiters, coaches, counselors) offer their services, and consumers discover and book them. Its defining property is that the platform itself cannot read session content — live media and confidential documents are end-to-end encrypted between the endpoints, stored PII is blinded, and no operator holds a standing decryption right or a break-glass path. Sources: [read.txt](read.txt) and the [platform overview](docs/architecture/overview.md).

## Long description

### What it builds

The end-to-end journey starts with discovery: a consumer types a request in natural language, AI parses it into a structured intent with abuse and appropriateness validation, and the platform filters candidates by semantic similarity, relation graph and slot availability before ranking them against criteria and rubrics. The consumer then books a slot and meets the provider in a live 1-1 session whose media and document bodies stay encrypted between the endpoints. Money follows the session: the consumer pays a session fee plus a booking fee, 100% of the session fee goes to the provider, and the tenant is the merchant of record on that charge and keeps the booking fee; optional premium subscriptions are a B2B product. Actors are B1 (platform owner), B2 (tenant marketplace owner) and C (providers and consumers, each with per-tenant isolated identity); independent providers ride the same key path under `org_id = provider:{provider_id}` rather than joining an organization.

### The privacy model — the core problem it solves

Privacy is not a feature bolted on; it is the constraint the architecture is built around. Four independent layers each protect a different thing: **L1 client-side E2EE** covers live media and confidential document bodies, with keys held only by the session endpoints; **L2 tenant/org keys** cover stored PII, booking fields and document envelopes through non-exportable OpenBao Transit keys; **L3 platform keys** cover system secrets and service tokens, sealed with SOPS/age; and **L4 TDE** covers database files and volumes at rest for compliance only — it is not a privacy control. A hard non-unwrap rule separates them: a lower layer must never unwrap a layer above it, so no single privileged operator can reach client content. Data is stored as opaque fields plus scoped blind indexes, never readable plaintext PII. Disclosure of session content is a per-artifact action taken by the authorized client, never a standing server key or an admin unwrap — there is no break-glass. See [crypto-layers.md](docs/architecture/crypto-layers.md) and [security.md](docs/architecture/security.md).

### Other problems solved

- **Structural multi-tenancy** — schema-per-tenant isolation with opaque, random IDs (never slugs), so tenant boundaries are a property of the data layout rather than a query filter.
- **Reliable money and booking flows** — Temporal sagas with automatic compensation for booking, payment, session and payout state changes; NATS JetStream for lightweight delayed work; a transactional outbox so a database commit and its event publish succeed or fail together; and a single-winner slot constraint enforced at the table level so two consumers cannot take the same slot.
- **AI-assisted discovery without exposing PII** — the search pipeline works over structured intents and consented artifacts only, so non-consented session content is technically unreachable by the AI path.
- **A self-hosted, OSS-only stack** — no managed cloud dependencies, with a minimal local mirror of production so behavior can be reproduced offline.

### Technical shape

CSPRNG is an Nx monorepo. Each runtime is a separate process sharing one Percona Server for PostgreSQL instance:

| Runtime | App                      | Owns                                                                |
| ------- | ------------------------ | ------------------------------------------------------------------- |
| Go      | `apps/core`              | Data, authority, business logic, payments and Temporal saga workers |
| NestJS  | `apps/gateway`           | External-facing API gateway                                         |
| Rust    | `apps/signal`            | WebRTC/SFU control plane and real-time signaling                    |
| Python  | `apps/ai`                | AI authority, inference and assistance                              |
| C#      | `apps/ops`               | Platform operations tooling                                         |
| Next.js | `apps/web`, `apps/admin` | Consumer and admin web surfaces                                     |
| WASM    | `apps/parser`            | Client-side parsing                                                 |

Shared infrastructure is Percona Postgres with `pg_tde`, `pgvector` and Apache AGE; SeaweedFS for ciphertext; OpenBao Transit for keys; Valkey for caching; and NATS with mTLS for service traffic. Local and production topology uses k3d, Tilt, Kustomize, ArgoCD and Caddy — all self-hosted.

### Honest maturity note

This is an in-progress build, not a shipped product. Extensive design documents, accepted and draft ADRs, and a ticket-first workflow describe the intended system; landed code includes OPAQUE authentication, tenant provisioning, the L2 key lifecycle and runtime scaffolds, while several end-to-end journeys and most v1 features remain open or in progress. Do not read the descriptions above as a claim that every journey is implemented. The [ticket index](docs/tickets/README.md) is the real progress tracker, and the [MVP → v1 roadmap](docs/architecture/roadmap-mvp-v1.md) defines what is in scope for the first release.

## Table of contents

### Product brief

- [read.txt](read.txt) — the one-page product brief: actors, privacy stance, discovery and payment model.

### Architecture decision records (ADRs)

- [ADR index](docs/adr/README.md) — every decision, its lifecycle and its review record.
- [ADR-001 — E2EE scope and key hierarchy](docs/adr/ADR-001-e2ee-key-hierarchy.md) — the four-layer model and the non-unwrap rule.
- [ADR-002 — Temporal workflows](docs/adr/ADR-002-temporal-workflows.md) — durable sagas with compensation.
- [ADR-003 — data layer](docs/adr/ADR-003-data-layer.md) — Percona with pg_tde, pgvector and Apache AGE.
- [ADR-004 — RBAC and RLS](docs/adr/ADR-004-rbac-rls.md) — roles and the tenant isolation model.
- [ADR-022 — WebRTC SFU and signaling](docs/adr/ADR-022-webrtc-sfu-signaling.md) — the live media control plane.
- [ADR-039 — client booking slots transport](docs/adr/ADR-039-client-journey-booking-slots-transport.md) — gRPC on core, REST on the gateway.

### Architecture specs

- [Platform overview](docs/architecture/overview.md) — system context, actors, runtimes and the doc map.
- [Architecture](docs/architecture/architecture.md) — modular-monolith shape, data ownership and key patterns.
- [Crypto layers](docs/architecture/crypto-layers.md) — L1–L4 mechanisms, blind indexes and key IDs.
- [Security architecture](docs/architecture/security.md) — trust boundaries, guarantees and disclosure.
- [Tenancy and data](docs/architecture/tenancy-data.md) — tenancy key, schema layout and org vs independent.
- [Authentication](docs/architecture/auth.md) — auth trajectory and day-one invariants.
- [MVP → v1 roadmap](docs/architecture/roadmap-mvp-v1.md) — release scope and critical path.
- [Monetization](docs/architecture/monetization.md) — session fees, booking fees and subscriptions.

### Tickets and process

- [Ticket index](docs/tickets/README.md) — the authoritative progress tracker.
- [House rules](docs/house-rules.md) — canonical operating principles and forbidden rules.
- [DOs and DON'Ts](docs/dos-and-donts.md) — quick reference for agents.
- [How to run tests](docs/how-to-run-tests.md) — test commands for each runtime.
- [Developer setup](docs/developer-setup.md) — local environment bring-up.

### Design and runbooks

- [Wireframes](docs/design/wireframes.md) — UI sketches for the main journeys.
- [Session log recovery runbook](docs/runbooks/session-log-recovery.md) — repairing session-log format defects.
- [Session log, 2026-11-23](docs/sessions/2026-11-23.md) — a worked example of the session record.

## Developer guide

### Run tasks

To run the dev server for your app, use:

```sh
bunx nx dev csprng
```

To create a production bundle:

```sh
bunx nx build csprng
```

To see all available targets to run for a project, run:

```sh
bunx nx show project csprng
```

These targets are either [inferred automatically](https://nx.dev/concepts/inferred-tasks?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects) or defined in the `project.json` or `package.json` files.

[More about running tasks in the docs &raquo;](https://nx.dev/features/run-tasks?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects)

### Add new projects

While you could add new projects to your workspace manually, you might want to leverage [Nx plugins](https://nx.dev/concepts/nx-plugins?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects) and their [code generation](https://nx.dev/features/generate-code?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects) feature.

Use the plugin's generator to create new projects.

To generate a new application, use:

```sh
bunx nx g @nx/next:app demo
```

To generate a new library, use:

```sh
bunx nx g @nx/react:lib mylib
```

You can use `bunx nx list` to get a list of installed plugins. Then, run `bunx nx list <plugin-name>` to learn about more specific capabilities of a particular plugin. Alternatively, [install Nx Console](https://nx.dev/getting-started/editor-setup?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects) to browse plugins and generators in your IDE.

[Learn more about Nx plugins &raquo;](https://nx.dev/concepts/nx-plugins?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects) | [Browse the plugin registry &raquo;](https://nx.dev/plugin-registry?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects)

### Set up CI!

#### Step 1

To connect to Nx Cloud, run the following command:

```sh
bunx nx connect
```

Connecting to Nx Cloud ensures a [fast and scalable CI](https://nx.dev/ci/intro/why-nx-cloud?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects) pipeline. It includes features such as:

- [Remote caching](https://nx.dev/ci/features/remote-cache?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects)
- [Task distribution across multiple machines](https://nx.dev/ci/features/distribute-task-execution?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects)
- [Automated e2e test splitting](https://nx.dev/ci/features/split-e2e-tasks?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects)
- [Task flakiness detection and rerunning](https://nx.dev/ci/features/flaky-tasks?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects)

#### Step 2

Use the following command to configure a CI workflow for your workspace:

```sh
bunx nx g ci-workflow
```

[Learn more about Nx on CI](https://nx.dev/ci/intro/ci-with-nx#ready-get-started-with-your-provider?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects)

### Install Nx Console

Nx Console is an editor extension that enriches your developer experience. It lets you run tasks, generate code, and improves code autocompletion in your IDE. It is available for VSCode and IntelliJ.

[Install Nx Console &raquo;](https://nx.dev/getting-started/editor-setup?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects)

## Commit conventions

This repo enforces [Conventional Commits](https://www.conventionalcommits.org/)
via [commitlint](https://commitlint.js.org/) (`commitlint.config.mjs`) and formats
staged files via [lint-staged](https://github.com/lint-staged/lint-staged)
(`.lintstagedrc.mjs`: `eslint --fix` + `prettier --write`).

```sh
feat(web): add login form
fix: handle empty API response
docs: update onboarding steps
```

Format: `<type>(<scope>): <subject>` — types: `build, chore, ci, docs, feat, fix,
perf, refactor, revert, style, test`. Subject max 100 chars. Merge/Revert
commits are ignored by default.

Hooks (installed automatically by `npm install` via the `prepare` script):

- `commit-msg` — rejects non-conventional messages.
- `pre-commit` — runs prettier + eslint on staged files only.

Bypass with `git commit --no-verify` only in emergencies (discouraged).

Keep commits atomic and scoped: one logical change per commit, narrowest
applicable scope (`feat(web): …`, not `feat: various fixes`).

Useful scripts: `npm run commitlint -- <file>`, `npm run lint-staged`,
`npm run format:check`, `npm run format:write`.

## Useful links

Learn more:

- [Learn more about this workspace setup](https://nx.dev/nx-api/next?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects)
- [Learn about Nx on CI](https://nx.dev/ci/intro/ci-with-nx?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects)
- [Releasing Packages with Nx release](https://nx.dev/features/manage-releases?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects)
- [What are Nx plugins?](https://nx.dev/concepts/nx-plugins?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects)

And join the Nx community:

- [Discord](https://go.nx.dev/community)
- [Follow us on X](https://twitter.com/nxdevtools) or [LinkedIn](https://www.linkedin.com/company/nrwl)
- [Our Youtube channel](https://www.youtube.com/@nxdevtools)
- [Our blog](https://nx.dev/blog?utm_source=nx_project&utm_medium=readme&utm_campaign=nx_projects)
