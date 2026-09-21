// Package relay implements the Phase 4 JetStream pipeline for TKT-126:
// transactional outbox relay + B1 audit store.
//
// # Pipeline architecture
//
//   audit_log_outbox (per-tenant schema)
//        │
//        ▼
//   Relay (polls outbox → publishes to NATS JetStream)
//        │  subject: audit.<slug>.<event_type>
//        │  dedup:   Nats-Msg-Id = outbox.id
//        ▼
//   NATS JetStream (stream: AUDIT, subjects: audit.>)
//        │
//        ▼
//   B1 Store (consumes → persists to public.b1_audit_events)
//        │
//        ▼
//   Platform admin queries (cross-tenant, no break-glass)
//
// The relay reads unprocessed rows from tenant schemas, publishes to
// JetStream with deduplication, and marks rows processed on ack. The B1
// store consumes the aggregated stream and writes to a platform-wide table
// for admin queries.
package relay
