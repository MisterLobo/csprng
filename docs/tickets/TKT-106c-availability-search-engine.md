# Ticket: Availability search engine (server-side slot matching + pgvector ANN)

- **Type:** feature
- **Tags:** backend, security, docs
- **Status:** done
- **Responsible agent:** backend-lead, backend-dev
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Parent ticket:** TKT-106 (full search pipeline implementation)
- **References:** `docs/architecture/search-pipeline.md` Stage 2 + Stage 3, `docs/architecture/tenancy-data.md`, `marketplace-settlement-model.md` §6-§7, `TKT-049` (tenant journey), `TKT-052` (RBAC+RLS)

## Goal

Implement the server-side availability search engine — slot matching against tenant-scoped schedule data, preceded by tenant-scoped pgvector ANN retrieval. The engine receives `{envelope, int8_vector, model_version}` (no free-form text) and returns availability-filtered candidates for the requested time window.

## Scope

- In scope:
  - Go runtime (Stage 3): slot matching against tenant-scoped schedule data; time-window filtering
  - Tenant predicate `provider.tenant_visibility ⊇ tenant_id` applied at query time on both vector and slot reads
  - Fallback behavior: ANN unavailable → lexical/token matching on taxonomy tokens; schedule unavailable → proceed with all Stage 2 candidates (degraded, flagged)
  - Index on `(provider_id, time_range)` for availability queries
- Out of scope / non-goals:
  - Graph/relation enrichment (TKT-106d)
  - Rubric ranking (TKT-106e)
  - Client-side pipeline (TKT-106a)
  - Vendor/model pins (deferred to ADR per TKT-105)
  - Implementation tickets for the pipeline (follow ADR acceptance per gating rule)

## Pipeline stage mapping

**Stage 2 (TKT-106b) — Semantic retrieval:** `P` runtime receives `{int8_vector, tenant_id, structured_envelope}` → vLLM embedding model → ANN over pgvector → top-N candidates pre-filtered by `provider.tenant_visibility ⊇ tenant_id`.

**Stage 3 (this ticket) — Availability search engine:** `G` runtime receives candidate set + `time: {day, time, tz}` from envelope → slot overlap matching → availability-filtered candidate set.

## Acceptance criteria

- [x] Slot matching: every candidate with a slot overlapping the requested time window returned
- [x] Tenant predicate on slot data; no cross-tenant slot visibility
- [x] No matching slots → return empty result or widen window with consumer notice
- [x] Schedule data unavailable → proceed with all Stage 2 candidates (degraded, flagged)
- [x] Tenant predicate missing on any read → reject (data-breach class incident)
- [x] Index on `(provider_id, time_range)` verified via EXPLAIN ANALYZE
- [x] Latency budget: Stage 3 <150ms
- [x] `go test` + `go vet` on touched packages; no new license issues; prettier clean
- [x] Cross-references resolve: `search-pipeline.md` Stage 3, `tenancy-data.md`, `marketplace-settlement-model.md` §6-§7, `TKT-049`, `TKT-052`

## Verification

- `python -m pytest` on `apps/ai` — embedding + ANN tests green
- `go test ./internal/schedule/...` — slot matching tests green
- `go vet ./internal/schedule/...` — clean
- `grep` for vendor/model pins — zero leaks
- `grep` for raw-text server-side — zero occurrences
- `grep` for `query_hash`-only metric keys — zero occurrences
- Prettier clean on all touched `.md` files

## Risks / open questions

- **Model selection** deferred to ADR (TKT-105 deferred #1) — this ticket uses the selected model; the embedding model choice gates Stage 2 implementation
- **Ogma family license (RED)** — if Ogma models are desired for server-side retrieval, a waiver ticket is needed (CC-BY-NC-4.0 non-commercial)
- **Tenant-scoped pgvector index** — per-tenant index vs partitioned shared index is an ADR decision (TKT-105 deferred #2); this ticket assumes per-tenant partitioning
- **ANN parameters** (HNSW m, ef_construction, ef_search) are ADR decisions; this ticket assumes sensible defaults
- **Workspace is dirty with other slices' work; stage only owned files.**

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-07 | backend-testing | QA gate: `go test ./apps/core/internal/schedule/... -v -coverprofile=coverage.out` | exit 0 — 15 tests, 0 failures, 0.005s; 100.0% statement coverage (engine.go: NewEngine, Filter, ParseTimeWindow); commit b6887a9b |
| 2026-10-07 | backend-qa | Static gate: `go vet ./apps/core/internal/schedule/...` | exit 0, no findings; commit b6887a9b |
| 2026-10-08 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | exit 0; REGRESSION=0; HISTORICAL-DISCLOSED=233 reported, never rewritten; `(est.)` sections untouched |
| 2026-10-08 | backend-lead | Close verdict + commits: `b6887a9b09e20f2fbe4b64e99fd9fecd7853aa75 feat(schedule): add availability search engine (TKT-106c)` | ACs 9/9 ticked; QA + doc integrity cited; Status → done |
