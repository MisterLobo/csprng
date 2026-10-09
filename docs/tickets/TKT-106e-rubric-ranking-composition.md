# Ticket: Rubric ranking composition (pure Go engine)

- **Type:** feature
- **Tags:** backend, docs
- **Status:** open
- **Responsible agent:** backend-lead
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Parent ticket:** [TKT-106](./TKT-106-search-pipeline-implementation.md) (full search pipeline implementation)
- **Depends on:** parent [TKT-106](./TKT-106-search-pipeline-implementation.md) + [TKT-106d](./TKT-106d-graph-relation-enrichment.md) (done — affinity features + degraded flag + shared version string + 000034 columns, consumed as rubric inputs) + [TKT-093](./TKT-093-marketplace-settlement-model.md) (done — neutral-stubbed feed)
- **References:** [search-pipeline.md Stage 7](../architecture/search-pipeline.md), [marketplace-settlement-model.md §6–§7](../architecture/marketplace-settlement-model.md), [ADR-018a](../adr/ADR-018a-search-enrichment-placement.md) D1a

## Goal

Implement the server-side rubric ranking composition stage — pure Go logic that produces the final ranked result list from four composable layers: EST (explicit signals), core rubric (weighted axes), settlement-aware signals, and diversity + tenant policy.

## Scope

- In scope:
  - Pure Go rubric engine (no AI/ML/inference model)
  - Four-layer composition: `EST_score → rubric_weighted_axes → diversity_re_rank → tenant_policy_filter → final_rank`
  - Rubric weights versioned, tenant-overridable, logged
  - Rubric version used at ranking time recorded in audit log
  - Settlement-aware signals behind a neutral stub with a defined interface (completion rate, refund history, dispute status feed trust and compliance axes per [marketplace-settlement-model.md §6–§7](../architecture/marketplace-settlement-model.md); values not redesigned here)
  - EST behind a pass-through stub (full EST gated on the consumer signal spec; computation home is G per [ADR-018a](../adr/ADR-018a-search-enrichment-placement.md) D1a)
  - Diversity + composition-weighting behind named stubs (algorithm verdict owned by its own ADR loop)
  - Cold-start handling: provider with no embeddings/history/reviews gets explicit cold-start path (flagged, not silently degraded)
  - Fallback: rubric config unavailable → default weights, flag, log; rubric engine error → fall back to Stage 4 semantic ordering, emitting the contracted single-valued flag (render owned by [TKT-106m](./TKT-106m-c2-search-wiring.md) / glossary)
  - Tenant override applied; cross-tenant override prevented
  - Single lane (scope-agreed, not split — one lane; stubs carry explicit dependencies; see Decision log R1)
  - Cross-reference handoff (not an AC): this ticket consumes [search-pipeline.md Stage 7](../architecture/search-pipeline.md), [marketplace-settlement-model.md §6–§7](../architecture/marketplace-settlement-model.md), and [TKT-093](./TKT-093-marketplace-settlement-model.md); owners of those docs are not gated by this ticket
- Out of scope / non-goals:
  - Semantic retrieval, availability, graph enrichment (prior stages)
  - Observability + audit + delivery ([TKT-106f](./TKT-106f-observability-audit.md))
  - Rubric weight values (these are configuration, not code — product/legal owns the values; the engine reads them)
  - Vendor/model pins (deferred to ADR per [TKT-105](./TKT-105-search-pipeline-model.md))

## Architecture

**Runtime:** `G` (Go 1.25 + Fiber, [TKT-026](./TKT-026-bun-migration-runner.md)). Pure business logic — no inference model. Rubric config lives in versioned config (tenant-overridable); the engine reads config + candidate features and produces ranked output. (Pipeline-stage numbering: rubric is [search-pipeline.md](../architecture/search-pipeline.md) Stage 7; the "Phase 5" label in the parent [TKT-106](./TKT-106-search-pipeline-implementation.md) map is parent-phase numbering, not the pipeline stage.)

**Ranking axes:** relevance (semantic + lexical match), availability fit, affinity (prior relationship, language match, org membership), trust signals (rating, completion rate, credentials), compliance (licensed in jurisdiction, KYC status), safety (no negative graph edges), diversity (deliberate result diversification), tenant policy (org-level allow/deny lists, white-label weighting).

**Settlement-aware signals** (stubbed, not redesigned): provider completion rate, refund history, dispute status feed trust and compliance axes behind a neutral stub with a defined interface. Follows [marketplace-settlement-model.md](../architecture/marketplace-settlement-model.md) principles (providers earn 100% of session fee; refund tiers affect provider compensation).

**Upstream contract:** consumes the [TKT-106d](./TKT-106d-graph-relation-enrichment.md) outputs as rubric inputs — per-candidate affinity features, the single-valued `degraded:graph-fallback` flag, and the opaque `rubric_version`; module + rubric config move lockstep via the shared version string, and the 000034 audit columns (`graph_fallback`, `rubric_version`) carry the flags this stage emits.

## Plan

1. backend-dev: build the pure-Go rubric engine (new package `apps/core/internal/ranking/`) — weighted-axis scoring over the [search-pipeline.md Stage 7](../architecture/search-pipeline.md) axes; no inference surface; land the pure-Go probe bar (AC1)
2. backend-dev: implement the four-layer composition (`EST_score → rubric_weighted_axes → diversity_re_rank → tenant_policy_filter → final_rank`) with per-axis score breakdowns; land the composition-ordering and breakdown-shape bars (AC6, AC14)
3. backend-dev: land the three stubs per the Decision log — settlement-neutral stub (R2), EST pass-through stub gated on the signal spec (R3), diversity/composition-weighting named stubs with the ADR dependency (R4) — plus the contracted single-valued flag emission (R5); land the stub bars (AC7, AC8)
4. backend-dev with backend-testing: land fixtures + fault-injection + isolation evidence — cold-start fixture, config-unavailable triple-assert, engine-error fault-injection, override-applied + foreign-override-rejected named tests, versioned/overridable/logged weight bars, version-emit, TenantContext-only regression + mutation predicate + NON-SKIPPABLE cross-tenant negative on 15432, and the latency bench (AC2–AC5, AC9–AC13, AC15, AC19–AC21)
5. QA gate (owner: testing + QA agents): run the ticket's scoped suite
   with coverage (`go test ./... -coverprofile=coverage.out`,
   `go tool cover -func=coverage.out`) and static analysis
   (`go vet ./...`); record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits
   landed, QA green cited from `## Audit`; record the close verdict +
   commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-09 | Pure-Go engine: no AI/ML/inference model in scoring | [search-pipeline.md Stage 7](../architecture/search-pipeline.md) defines ranking as pure logic over weighted axes; the inputs (candidate features, config weights) are already Go-held facts, so an inference hop buys no signal and adds a failure domain | Inference-assisted scoring (rejected: contradicts the Stage 7 contract and adds an unbudgeted model dependency to a deterministic stage) |
| 2026-10-09 | EST computed in G per [ADR-018a](../adr/ADR-018a-search-enrichment-placement.md) D1a | EST inputs are the consumer's own structured data plus Go-held stores; a P second hop for EST would reintroduce exactly the deleted hop class (network crossing + failure domain to compute over data G already holds) | P-second-hop EST (rejected: needs its own gRPC deadline plus a justification stronger than "the chain once named P" — none produced) |
| 2026-10-09 | R1 scope-agreed-not-split: one lane, stubs carry explicit dependencies | The eight behaviors share one engine, one package, and one close bar; splitting would manufacture blocked ownerless tickets (each stub half would gate on an interface its sibling owns) while a scope-agreed row keeps the single lane shippable | Splitting into per-layer subtickets (rejected: manufactures blocked ownerless tickets with no independent close bar each) |
| 2026-10-09 | R2 settlement behind a neutral stub with a defined interface; no new settlement ticket now | [TKT-093](./TKT-093-marketplace-settlement-model.md) is done but superseded-in-part (§12 noted); the rubric needs the feed shape now, not the final values — a neutral stub (zero-contribution signals, fixed interface) keeps ranking shippable and hedges drift without redesigning settlement here | New settlement ticket now (rejected: blocks ranking on a redesign this ticket explicitly does not own); inlining live settlement values (rejected: enshrines superseded-in-part values as contract) |
| 2026-10-09 | R3 EST behind a pass-through stub; full EST gated on the signal-spec dependency | The EST home is settled (D1a) but the consumer signal spec is absent — a pass-through stub (identity ordering contribution, spec-shaped inputs) proves the composition slot without inventing the spec | Inventing the signal spec inline (rejected: spec design belongs to its own pass with consumer input); dropping the EST layer (rejected: breaks the four-layer composition contract) |
| 2026-10-09 | R4 diversity/composition-weighting behind named stubs with the ADR dependency; no inline verdict | The diversification algorithm (shuffle vs calibrated diversity) is a policy decision needing its own ADR loop; named stubs (fixed names, fixed re-rank slots) hold the composition shape while the verdict is open | Inline algorithm verdict (rejected: needs its own review loop — this ticket cannot be the sole reviewer of a policy decision) |
| 2026-10-09 | R5 engine-error path emits the contracted single-valued flag; render owned by [TKT-106m](./TKT-106m-c2-search-wiring.md) / glossary — no second notice path | The two-layer flag contract (machine flag here, human render in the C2 surface) already binds via the 106d precedent; a second notice path in this ticket would fork the notice contract | Second notice path in this ticket (rejected: forks the contracted two-layer notice shape) |
| 2026-10-09 | R6 TKT-093 drift risk retired | [TKT-093](./TKT-093-marketplace-settlement-model.md) is done and the neutral stub already hedges drift (stub interface pins the feed shape; value changes land behind it) — the fear restates a hedge that exists | Keeping the drift blocker (rejected: done means done; the hedge is landed, not promised) |
| 2026-10-09 | B5 latency bound pinned: p95 under 100ms for 20 candidates, pure compute, no DB | Twenty candidates is the 106d fan-out width this stage consumes, so the bench measures the real input shape; pure compute needs no venue (no DB in the ranking path), keeping the bar hermetic and runnable anywhere | Unbounded budget (rejected: unmeasurable — a budget with no candidate count proves nothing); venue-backed bench (rejected: ranking touches no store, so a venue would gate a hermetic bar on infra) |
| 2026-10-10 | backend-dev slice: pure in-memory/config overrides, no persistence (migration chain not triggered) | The 21 bars are satisfiable without stored shape — overrides resolve from in-memory fixtures plus a SQL read path whose venue test uses a session TEMPORARY table (no migration, no model, no committed DDL); persisting overrides would invoke the Go-first chain (Bun model → register → migrate diff → same commit) for zero AC benefit | Bun model + migration for overrides now (rejected: no AC requires durable overrides; adds schema surface the ticket explicitly defers) |
| 2026-10-10 | backend-dev slice: single contracted machine flag `degraded:rubric-fallback` for both degraded paths | R5 contracts single-valued emission; config-unavailable and engine-error are both "rubric did not rank on live weights", so one flag value covers both and Result.Flags is single-valued by construction (nil or exactly one element); keeps the two-layer notice shape fork-free | Per-cause flag enum (rejected: second value forks the contracted single-valued shape; render stays with TKT-106m/glossary) |
| 2026-10-10 | backend-dev slice: EST stub scores neutral 0 for every input (no weighting invented) | R3 forbids inventing the signal spec inline; any non-constant EST score would BE a weighting verdict, so the stub contributes identity ordering (stable) while threading the spec-shaped ESTInput into the rank path for slot proof | Heuristic EST composition (rejected: spec design belongs to its own pass with consumer input) |
| 2026-10-10 | backend-dev slice: weight-shape faults fall back, tenant faults fail closed | An invalid weight set is an engine fault (rank on Stage 4 order + flag); a foreign override or missing TenantContext is a security signal (loud error, never a fallback that could mask bleed) — same split as the 106d missing-context posture | Uniform error-or-fallback for all faults (rejected: conflates a fault to degrade with a signal to deny) |
| 2026-10-10 | backend-dev slice HOLD: commit blocked on shared-index interleave (escalated, not resolved) | Slice is complete and green, but the shared index also stages `docs/runbooks/session-log-recovery.md` + `scripts/recover-session-log.sh` (supervisor runbook lane, not this slice); the atomic-commit gate refuses the 9-path/4-root staged set, and committing would absorb foreign scope while unstaging would disturb it — both forbidden, so the 7 staged slice paths wait for the foreign paths to clear | Absorbing foreign paths with Gate-Override (rejected: misattributes another lane's scope into this commit); `git reset` on foreign paths (rejected: disturbs another lane's prepared commit); `git commit --no-verify` (rejected: skips the very gate that caught this) |

## Acceptance criteria

- [ ] Rubric scoring is pure Go logic — no AI/ML/inference model — pass: `rg -ri "cgo|tensorflow|torch|onnx|inference|model\.Predict" apps/core/internal/ranking/ → exit 1 (zero hits)`
- [ ] Rubric weights are versioned — pass: `go test ./apps/core/internal/ranking/ -run TestRubricWeightsVersioned -v -count=1 → exit 0`
- [ ] Rubric weights are tenant-overridable — pass: `go test ./apps/core/internal/ranking/ -run TestRubricWeightsTenantOverridable -v -count=1 → exit 0`
- [ ] Rubric weight resolution is logged — pass: `go test ./apps/core/internal/ranking/ -run TestRubricWeightsLogged -v -count=1 → exit 0`
- [ ] Rubric version used at ranking time recorded in audit log — pass: `go test ./apps/core/internal/ranking/ -run TestRubricVersionRecordedInAudit -v -count=1 → exit 0`
- [ ] Four-layer composition order holds (EST → rubric → diversity → tenant policy → final rank) — pass: `go test ./apps/core/internal/ranking/ -run TestFourLayerCompositionOrder -v -count=1 → exit 0`
- [ ] Settlement-aware signals behind the neutral stub feed trust + compliance axes — pass: `go test ./apps/core/internal/ranking/ -run TestSettlementSignalsNeutralStub -v -count=1 → exit 0`
- [ ] EST behind the pass-through stub (full EST gated on the signal spec) — pass: `go test ./apps/core/internal/ranking/ -run TestESTPassThroughStub -v -count=1 → exit 0`
- [ ] Cold-start handling: provider with no embeddings/history/reviews gets the explicit cold-start path — pass: `go test ./apps/core/internal/ranking/ -run TestColdStartExplicitPath -v -count=1 → exit 0`
- [ ] Rubric config unavailable → default weights + flag + log fallback (triple-assert, single probe) — pass: `go test ./apps/core/internal/ranking/ -run TestConfigUnavailableFallback -v -count=1 → exit 0 (asserts all three in one test)`
- [ ] Rubric engine error → fall back to Stage 4 semantic ordering emitting the contracted single-valued flag (no render claim) — pass: `go test ./apps/core/internal/ranking/ -run TestEngineErrorEmitsFlag -v -count=1 → exit 0`
- [ ] Tenant override applied — pass: `go test ./apps/core/internal/ranking/ -run TestTenantOverrideApplied -v -count=1 → exit 0`
- [ ] Cross-tenant override prevented — pass: `go test ./apps/core/internal/ranking/ -run TestForeignOverrideRejected -v -count=1 → exit 0`
- [ ] Per-axis score breakdown produced with shape test (UI can render "why this provider"; disputes can audit) — pass: `go test ./apps/core/internal/ranking/ -run TestPerAxisBreakdownShape -v -count=1 → exit 0`
- [ ] Latency budget p95 under 100ms for 20 candidates — pass: `go test ./internal/ranking/ -bench BenchmarkRank -benchtime 100x -run '^$' → p95 below 100ms for 20 candidates (venue: no DB needed — pure compute)`
- [ ] Go test toolchain green on the ranking module — pass: `go test ./apps/core/internal/ranking/... -count=1 → exit 0`
- [ ] Go vet clean on the ranking module — pass: `go vet ./apps/core/internal/ranking/... → exit 0 (zero output)`
- [ ] No new license issues — pass: `go list -m all | rg -i "GPL|AGPL" → exit 1 (zero hits)`
- [ ] TenantContext-only override resolution regression — pass: `go test ./apps/core/internal/ranking/ -run TestTenantContextOnlyResolution -v -count=1 → exit 0`
- [ ] Mutation-style predicate: planting an unpredicated override read turns its test red — pass: `go test ./apps/core/internal/ranking/ -run TestOverrideReadRequiresTenantPredicate -v -count=1 → exit 0 (green; fails when the planted unpredicated query is substituted)`
- [ ] Cross-tenant isolation negative, NON-SKIPPABLE, on the sanctioned venue (port 15432, never 5432): an override scoped to another tenant never applies; missing venue calls `t.Fail` (no `t.Skip` path exists); venue HAS AGE since 58aa23bf — runnable, no block caveat; fail-not-skip — pass: `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./apps/core/internal/ranking/ -run TestCrossTenantOverrideIsolation -v -count=1 → exit 0 with zero cross-tenant rows applied`

## Verification

- `rg -ri "cgo|tensorflow|torch|onnx|inference|model\.Predict" apps/core/internal/ranking/` → exit 1 (zero hits — pure Go)
- `go test ./apps/core/internal/ranking/ -run 'TestRubricWeightsVersioned|TestRubricWeightsTenantOverridable|TestRubricWeightsLogged|TestRubricVersionRecordedInAudit|TestFourLayerCompositionOrder|TestSettlementSignalsNeutralStub|TestESTPassThroughStub|TestColdStartExplicitPath|TestConfigUnavailableFallback|TestEngineErrorEmitsFlag|TestTenantOverrideApplied|TestForeignOverrideRejected|TestPerAxisBreakdownShape|TestTenantContextOnlyResolution|TestOverrideReadRequiresTenantPredicate' -v -count=1` → exit 0
- `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./apps/core/internal/ranking/ -run TestCrossTenantOverrideIsolation -v -count=1` → exit 0, zero cross-tenant rows applied (NON-SKIPPABLE — `t.Fail` on missing venue, never `t.Skip`)
- `go test ./internal/ranking/ -bench BenchmarkRank -benchtime 100x -run '^$'` → p95 below 100ms for 20 candidates (venue: no DB needed — pure compute)
- `go test ./apps/core/internal/ranking/... -count=1` → exit 0
- `go vet ./apps/core/internal/ranking/...` → exit 0 (zero output)
- `go list -m all` piped to `rg -i "GPL|AGPL"` → exit 1 (zero hits, GREEN)
- `node scripts/gate-doc-integrity.mjs --quiet` → exit 0 (ticket-corpus check, read-only)

## Verification (backend-dev slice, 2026-10-10 — appended, never rewritten)

- `rg -ri "cgo|tensorflow|torch|onnx|inference|model\.Predict" apps/core/internal/ranking/` → exit 1 (zero hits)
- `go test ./internal/ranking/ -count=1 -v` (from `apps/core/`) → exit 0, 17/17 PASS (16 AC-named + TestGraphFallbackPassthrough extra)
- `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./internal/ranking/ -run TestCrossTenantOverrideIsolation -v -count=1` → exit 0, exactly 1 own-tenant row applied, zero cross-tenant rows (NON-SKIPPABLE — no `t.Skip` in file; venue probed open on 15432 before running)
- `go test ./internal/ranking/ -bench BenchmarkRank -benchtime 100x -run '^$'` → PASS, p95 21µs for 20 candidates (budget 100ms; pure compute, no DB)
- `go vet ./internal/ranking/...` → exit 0 (zero output)
- `go list -m all | rg -i "GPL|AGPL"` (from `apps/core/`) → exit 1 (zero hits; no new dependencies — stdlib + existing `authz` + test-only `pgx/stdlib` already in `go.mod`)
- Slice files: `apps/core/internal/ranking/` greenfield — `doc.go` (24), `weights.go` (311), `stubs.go` (129), `ranking.go` (431), `ranking_test.go` (463), `isolation_test.go` (98); `enrich/` and all other packages untouched

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | testing + QA agents | QA gate: `go test ./... -coverprofile=coverage.out` + `go tool cover -func=coverage.out` | pending |
| pending | QA agent | Static gate: `go vet ./...` | pending |
| pending | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | pending |
| pending | team lead | Close verdict + commits | pending |

## Risks / open questions

- **Rubric weight values** are configuration owned by product/legal — the engine reads them, doesn't define them. The weight values themselves are out of scope for this ticket.
- **TKT-093 done; superseded-in-part §12 noted; drift hedged by neutral stub.**
- **EST (Explicit Signal Trees)** — the consumer opt-in signal model needs a design pass; this ticket ships the pass-through stub and takes the signal spec as a dependency. EST computed in G as part of rubric composition per [ADR-018a](../adr/ADR-018a-search-enrichment-placement.md) D1a (a P second hop would reintroduce the deleted hop class).
- **Diversity re-ranker** — deliberate result diversification ships as a named stub; the algorithm (random shuffle vs calibrated diversity) is deferred to its own ADR loop, which owns the verdict.
- **Workspace is dirty with other slices' work; stage only owned files.**
