# Ticket: Observability + audit + encrypted result delivery

- **Type:** feature
- **Tags:** backend, devops, security, docs
- **Status:** draft
- **Responsible agent:** backend-lead, devops
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Parent ticket:** TKT-106 (full search pipeline implementation)
- **References:** `docs/architecture/search-pipeline.md` Stage 6, `docs/architecture/tech-stacks.md` (OTel, OpenBao, NATS), `docs/architecture/crypto-layers.md`

## Goal

Implement privacy-preserving observability, audit hooks, and encrypted result delivery for the full search pipeline. Every stage logs stage-name + tenant_id + envelope_hash + candidate counts + rubric_version — never raw text, PII, or key bytes. Metrics are bucketed by tenant_id. Results are encrypted under the consumer session key before passing through the gateway boundary.

## Scope

- In scope:
  - Per-stage logging: stage name, tenant_id, envelope_hash, candidate_count_in, candidate_count_out, rubric_version, stage duration
  - Never logged: raw NL query, PII-filtered text, key bytes, wrapped DEKs, blind-index keys/values, plaintext PII
  - Vectors hashed in debug logs (kid + scope labels only, per `crypto-layers.md` §4)
  - Metrics bucketed by `tenant_id`; per-stage latency histograms, candidate set size trajectories, fallback invocation counts, filter false-positive rates
  - Metric cardinality constrained by `tenant_id` bucketing (query-hash-only metrics leak query content — banned)
  - OTel spans carry `kid` + scope labels only across all runtime boundaries (N → P → G → R)
  - Audit hooks: stage-boundary records (envelope_hash, stage_name, candidates_in_out, rubric_version, EST_score_components, final_ranked_ids)
  - Audit is best-effort for delivery, mandatory for compliance — failed audit write does not block result
  - Result delivery: G produces final ranked list → N (NestJS gateway) routing boundary → encrypted under consumer session key → client
  - Metadata (candidate count, rank positions) tenant-scoped before encryption
  - No session keys on NATS; service traffic uses mTLS
  - Retention per tenant config and regulation
- Out of scope / non-goals:
  - Log aggregation infrastructure (Loki/Tempo/Mimir/Grafana — already chosen in `tech-stacks.md`)
  - Retention enforcement mechanism (deferred to Audit ADR — TKT-105 deferred #9)
  - Implementation tickets (follow ADR acceptance per gating rule)

## Architecture

**Observability stack:** OTel collector + Loki/Tempo/Mimir/Grafana (all self-hosted, Apache-2.0). Spans carry `kid` + scope labels only. No key bytes, wrapped DEKs, blind-index values, or plaintext PII in logs/metrics/traces/spans.

**Audit:** Stage-boundary audit records. Best-effort for delivery (failed write does not block response), mandatory for compliance. Retention per tenant config and regulation.

**Encryption:** Result encrypted under consumer session key before passing through the N gateway routing boundary. The gateway routes but never sees plaintext content. Session keys are endpoint-held (L1 client-side E2EE, per `crypto-layers.md`); no standing decryption right; no break-glass.

**Cache keys:** `(tenant_id, envelope_hash, rubric_version)` — never `query_hash` alone. A query-hash-only metric key would leak query content into observability.

## Acceptance criteria

- [ ] OTel spans carry `kid` + scope labels only across all runtime boundaries (N → P → G → R)
- [ ] No raw NL query, PII, key bytes in logs/metrics/traces/spans (verified via grep)
- [ ] Metrics bucketed by `tenant_id`; no `query_hash`-only keys (verified via grep)
- [ ] Vectors hashed in debug logs (kid + scope labels only)
- [ ] Audit records complete; failed audit write does not block result
- [ ] Result encrypted under consumer session key before passing through gateway boundary
- [ ] No session keys on NATS; service traffic uses mTLS
- [ ] Cache keys use `(tenant_id, envelope_hash, rubric_version)` — never `query_hash` alone
- [ ] Retention per tenant config and regulation (policy stated; enforcement deferred to Audit ADR)
- [ ] Per-stage latency histograms, candidate set size trajectories, fallback invocation counts logged
- [ ] `go test` / `cargo test` / `npx jest` as applicable; `go vet` / `cargo clippy` clean; no new license issues; prettier clean
- [ ] Cross-references resolve: `search-pipeline.md` Stage 6, `crypto-layers.md` §4-§5, `tech-stacks.md` (OTel, OpenBao, NATS), `auth.md` (session keys)

## Verification

- `grep` for raw NL query in logs/metrics/traces — zero occurrences
- `grep` for `query_hash`-only metric keys — zero occurrences
- `grep` for key bytes in logs — zero occurrences
- `grep` for session keys on NATS subjects — zero occurrences
- Cache key strategy grep — `(tenant_id, envelope_hash, rubric_version)` present
- `go test` + `go vet` / `cargo test` + `cargo clippy` — clean
- Prettier clean on all touched `.md` files

## Risks / open questions

- **Audit retention enforcement** is deferred to a future Audit ADR (TKT-105 deferred #9) — policy stated here, mechanism not yet implemented
- **Envelope_hash computation** — the hash must be deterministic per-stage and privacy-preserving (no raw text input). The exact construction is an ADR decision
- **Tenant-scoped metric sampling** — sampling must preserve tenant distribution; the sampling strategy is an ADR decision
- **Encrypted result delivery** — the session key lifecycle (derivation, rotation, revocation) is governed by `crypto-layers.md` L1; this ticket consumes that infrastructure without redefining it
- **Workspace is dirty with other slices' work; stage only owned files.**
