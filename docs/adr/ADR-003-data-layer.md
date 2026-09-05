# ADR-003: Data Layer — Percona Server for PostgreSQL with Extensions

- **Status:** accepted
- **Tags:** database, security, backend
- **Date:** 2026-09-06

## Context

The platform requires a relational database for domain data, vector similarity search for discovery, graph traversal for the relation graph, and compliance-grade encryption at rest. These needs must be met with self-hosted infrastructure and OSS-friendly licensing.

## Decision

**Percona Server for PostgreSQL 18** with three Postgres extensions running in a single instance:

| Extension    | Purpose                                                           |
| ------------ | ----------------------------------------------------------------- |
| `pg_tde`     | Transparent Data Encryption — database files and volumes at rest  |
| `pgvector`   | Vector similarity search — provider/service embeddings            |
| `Apache AGE` | Graph database — relation graph (bookings, sessions, preferences) |

Single database instance, single backup, single connection pool (PgBouncer), single TDE coverage boundary, single RLS enforcement point.

## Why Percona over Vanilla Postgres

| Factor     | Vanilla Postgres                    | Percona Server for PostgreSQL           |
| ---------- | ----------------------------------- | --------------------------------------- |
| pg_tde     | Experimental (not production-ready) | **Production-ready**                    |
| License    | PostgreSQL License (permissive)     | Percona License (permissive, BSD-like)  |
| Operations | Standard                            | Same as Postgres — no new skills needed |

## Why Apache AGE over Neo4j

| Factor                 | Neo4j                             | Apache AGE                          |
| ---------------------- | --------------------------------- | ----------------------------------- |
| Deployment             | Separate JVM service              | Postgres extension — zero new infra |
| License                | GPLv3 (Community) / commercial    | Apache-2.0                          |
| Operational burden     | New lifecycle, backup, monitoring | Shares Percona entirely             |
| TDE coverage           | Separate                          | Full — same instance                |
| pgvector compatibility | N/A                               | Full — one DB for both              |

Graph isolation model: per-tenant named graphs (`kid_{tenant_id}`), openCypher queries, RLS applies to vertex/edge tables.

## Why pgvector over Dedicated Vector DB

A dedicated vector store (Pinecone, Weaviate, Qdrant) would add a new service, new backup story, and a separate consistency boundary. pgvector in-Percona is sufficient for the current scale; the migration path to a dedicated vector DB is straightforward if needed later.

## Storage Layout

- `public` schema: shared reference data, platform config (tenant-scoped with RLS)
- `kid_{id}` schemas: per-tenant domain data
- `ag_catalog` (Apache AGE): per-tenant named graphs
- `temporal` schema: Temporal persistence (separate database in same instance)

## Alternatives Rejected

| Alternative                             | Reason Rejected                                      |
| --------------------------------------- | ---------------------------------------------------- |
| Managed Postgres (RDS, Cloud SQL, etc.) | Violates self-hosted constraint                      |
| Neo4j for graph                         | Separate service, GPLv3, extra ops burden            |
| Dedicated vector DB (Pinecone, etc.)    | Adds new infra; pgvector sufficient at current scale |
| Vanilla Postgres + vanilla TDE          | TDE experimental in vanilla Postgres                 |
| SQL Server, Oracle                      | License incompatible with OSS policy                 |

## Deferred

- Blind-index construction for searchable encrypted fields (ADR-001 follow-on)
- AGE graph schema: edge types, vertex properties, feature-store key shape

## References

- `docs/architecture/tech-stacks.md` §Data
- `docs/architecture/rbac-rls.md` §3.6
- `docs/architecture/consumer-discovery.md`
