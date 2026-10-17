// Package observability implements the privacy-preserving observability
// contract for the AI search pipeline (TKT-106f, search-pipeline.md §2.4
// and Stage 8).
//
// The package owns four things, all pinned by the ticket:
//
//   - StageRecord — the per-stage log record layout. It carries stage
//     name, tenant id, envelope hash, candidate counts in/out, rubric
//     version, stage duration, the log-safe kid, and scope labels. It
//     has NO field for raw NL text, PII-filtered text, key bytes,
//     wrapped DEKs, blind-index keys/values, or plaintext PII, and it
//     never gains one: the record layout IS the privacy boundary.
//   - Span and metric emission via OpenTelemetry. Spans carry `kid` plus
//     scope labels only (crypto-layers.md §4). Metrics are bucketed by
//     tenant_id so a query-content-bearing key cannot leak query content
//     into observability.
//   - The cross-stage cache key (tenant_id, envelope_hash,
//     rubric_version) — never a query-hash-only key, which would allow
//     cross-tenant bleed and leak query content.
//   - The encrypted result-delivery boundary: the Go runtime produces the
//     final ranked list, encrypts it under the consumer session key, and
//     hands the NestJS gateway only ciphertext (search-pipeline.md Stage
//     8, ADR-018a v1 path N→P→G→N).
//
// Privacy non-negotiables (search-pipeline.md §1 Rule 4, §2.4;
// crypto-layers.md §4):
//
//   - No raw NL query, PII-filtered text, key bytes, wrapped DEKs,
//     blind-index keys/values, or plaintext PII appear in logs, metrics,
//     traces, or spans.
//   - Vectors are hashed in debug logs; the log line carries the kid and
//     scope labels, never the vector.
//   - No session key material appears on any NATS subject; service
//     traffic uses mTLS (owned by the infra lane, not this package).
//
// Tenant scoping is carried on every emission: stage logs, spans, and
// metrics all take tenant_id from the authenticated session-derived
// context, never from a request body.
package observability
