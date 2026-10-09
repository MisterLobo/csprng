# Ticket: Rubric ranking composition (pure Go engine)

- **Type:** feature
- **Tags:** backend, docs
- **Status:** draft
- **Responsible agent:** backend-lead, backend-dev
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Parent ticket:** TKT-106 (full search pipeline implementation)
- **References:** `docs/architecture/search-pipeline.md` Stage 5, `marketplace-settlement-model.md` §6-§7, `TKT-093` (settlement model)

## Goal

Implement the server-side rubric ranking composition stage — pure Go logic that produces the final ranked result list from four composable layers: EST (explicit signals), core rubric (weighted axes), settlement-aware signals, and diversity + tenant policy.

## Scope

- In scope:
  - Pure Go rubric engine (no AI/ML/inference model)
  - Four-layer composition: `EST_score → rubric_weighted_axes → diversity_re_rank → tenant_policy_filter → final_rank`
  - Rubric weights versioned, tenant-overridable, logged
  - Rubric version used at ranking time recorded in audit log
  - Settlement-aware signals (completion rate, refund history, dispute status) feed trust and compliance axes — linked from `marketplace-settlement-model.md` §6-§7, not redesigned here
  - Cold-start handling: provider with no embeddings/history/reviews gets explicit cold-start path (flagged, not silently degraded)
  - Fallback: rubric config unavailable → default weights, flag, log; rubric engine error → fall back to Stage 4 semantic ordering with consumer notice
  - Tenant override applied; cross-tenant override prevented
- Out of scope / non-goals:
  - Semantic retrieval, availability, graph enrichment (prior stages)
  - Observability + audit + delivery (TKT-106f)
  - Rubric weight values (these are configuration, not code — product/legal owns the values; the engine reads them)
  - Vendor/model pins (deferred to ADR per TKT-105)

## Architecture

**Runtime:** `G` (Go 1.25 + Fiber, TKT-026). Pure business logic — no inference model. Rubric config lives in versioned config (tenant-overridable); the engine reads config + candidate features and produces ranked output.

**Ranking axes:** relevance (semantic + lexical match), availability fit, affinity (prior relationship, language match, org membership), trust signals (rating, completion rate, credentials), compliance (licensed in jurisdiction, KYC status), safety (no negative graph edges), diversity (deliberate result diversification), tenant policy (org-level allow/deny lists, white-label weighting).

**Settlement-aware signals** (linked, not redesigned): provider completion rate, refund history, dispute status feed trust and compliance axes. Follows `marketplace-settlement-model.md` principles (providers earn 100% of session fee; booking fee is platform revenue; refund tiers affect provider compensation).

## Acceptance criteria

- [ ] Rubric scoring is pure Go logic — no AI/ML/inference model (verified via code inspection)
- [ ] Rubric weights versioned, tenant-overridable, logged
- [ ] Rubric version used at ranking time recorded in audit log
- [ ] Four-layer composition: EST → rubric → diversity → tenant policy → final rank
- [ ] Settlement-aware signals (completion rate, refund history, dispute status) feed trust + compliance axes
- [ ] Cold-start handling: provider with no embeddings/history/reviews gets explicit cold-start path (flagged, not silently degraded)
- [ ] Rubric config unavailable → default weights, flag, log fallback
- [ ] Rubric engine error → fall back to Stage 4 semantic ordering with consumer notice
- [ ] Tenant override applied; cross-tenant override prevented (verified via tests)
- [ ] Per-axis score breakdown produced (UI can render "why this provider"; disputes can audit)
- [ ] Latency budget: <100ms
- [ ] `go test` + `go vet` on `apps/core` ranking module; no new license issues; prettier clean
- [ ] Cross-references resolve: `search-pipeline.md` Stage 5, `marketplace-settlement-model.md` §6-§7, `TKT-093`

## Verification

- `go test ./internal/ranking/...` — rubric tests green (including cold-start, tenant-override, fallback)
- `go vet ./internal/ranking/...` — clean
- `grep` for AI/ML/inference model in ranking package — zero occurrences
- `grep` for cross-tenant rubric application — zero occurrences
- `grep` for vendor/model pins — zero leaks
- Prettier clean on all touched `.md` files

## Risks / open questions

- **Rubric weight values** are configuration owned by product/legal — the engine reads them, doesn't define them. The weight values themselves are out of scope for this ticket.
- **Settlement signal integration** links to `marketplace-settlement-model.md` §6-§7 — that model is still open (TKT-093), so settlement-aware signals may change before this ticket lands
- **EST (Explicit Signal Trees)** — the consumer opt-in signal model needs a design pass; this ticket assumes EST inputs are available from the consumer's structured data; EST computed in G as part of rubric composition per ADR-018a D1a (a P second hop would reintroduce the deleted hop class — see ADR-018a)
- **Diversity re-ranker** — deliberate result diversification is a policy decision; the algorithm (random shuffle vs calibrated diversity) is deferred
- **Workspace is dirty with other slices' work; stage only owned files.**
