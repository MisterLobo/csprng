# Tickets index

Tracking for `docs/tickets/`. Filename format: `TKT-NNN-<short-slug>.md` (NNN = zero-padded, sequential by creation). Status lifecycle: `draft` → `open` → `in-progress` → `qa` → `done`, or `closed` (canceled, superseded by another ticket, or merged — always record why). Detail lives in the ticket file; the Supervisor updates this index when a ticket opens or closes.

Tags use a shared area vocabulary (max 3 per ticket, most-specific first): `architecture`, `backend`, `frontend`, `database`, `devops`, `security`, `crypto`, `research`, `process`, `docs`, `dx`, `vision`. Tickets carry them in a `- **Tags:**` header line; this table mirrors them.

| Ticket                                                 | Title                                           | Type    | Tags                         | Status |
| ------------------------------------------------------ | ----------------------------------------------- | ------- | ---------------------------- | ------ |
| [TKT-001](TKT-001-commit-lint-setup.md)                | Setup git commit lints and message formatting   | feature | dx, process                  | done   |
| [TKT-002](TKT-002-research-team.md)                    | Add research team + backend/frontend dev agents | feature | process, research            | done   |
| [TKT-003](TKT-003-read-txt-vision-principles.md)       | Update read.txt with agreed privacy principles  | docs    | docs, vision, security       | done   |
| [TKT-004](TKT-004-crypto-layers-doc.md)                | Official crypto-layers doc for agents           | docs    | crypto, security, docs       | done   |
| [TKT-005](TKT-005-platform-architecture-design.md)     | Platform architecture and design docs           | docs    | architecture, docs           | done   |
| [TKT-006](TKT-006-testing-agents.md)                   | Testing agents for backend/frontend teams       | feature | process                      | done   |
| [TKT-007](TKT-007-architecture-diagram-tech-stacks.md) | Architecture diagram + recommended tech stacks  | docs    | architecture, docs           | done   |
| [TKT-008](TKT-008-adopt-temporal.md)                   | Adopt Temporal for durable workflows            | docs    | architecture, docs           | done   |
| [TKT-009](TKT-009-auth-design.md)                      | Auth design OPAQUE-first, passkeys-next         | docs    | architecture, security, docs | done   |
| [TKT-010](TKT-010-license-policy.md)                   | License-first policy with registry              | docs    | process, docs                | done   |
| [TKT-011](TKT-011-consumer-discovery-pipeline.md)      | Consumer-discovery pipeline design              | docs    | architecture, security, docs | done   |
