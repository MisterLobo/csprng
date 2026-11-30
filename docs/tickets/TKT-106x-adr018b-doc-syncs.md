<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: ADR-018b doc syncs — search-pipeline.md, temporal-workflows.md, consumer-discovery.md, ADR-019

- **Type:** docs
- **Priority:** P3
- **Tags:** docs, architecture, backend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Parent ticket:** [TKT-106](TKT-106-search-pipeline-implementation.md) (full search pipeline implementation)

## Goal

Five architecture docs and one ADR are synced by their owners to reflect the `N→G→P→G→N` topology reorder. The syncs are separate commits (not part of the ADR) and are recorded in each doc's decision log or revision history.

## Background / context

ADR-018b (accepted 2026-10-19) Consequences section lists the doc syncs:

> On acceptance, five architecture docs are synced by their owners (separate commits, not this ADR):
> - `search-pipeline.md` §2.1 Stage 3 — "N routes; P parses" → "G routes to P for parse"
> - `search-pipeline.md` §2.1 Stage 4 — "P (Python AI authority)" owner → "G calls P for embedding, G runs ANN"
> - `search-pipeline.md` §2.2 Per-stage budgets — Stage 3/4 ownership and latency attribution updated
> - `search-pipeline.md` §2.4 — stale `N → P → G → N` runtime-letter sequence updated to `N→G→P→G→N`
> - `temporal-workflows.md` §1.5 — owner annotation "Semantic search (P)" → "(P embeds; G runs ANN)"; the function order itself is unchanged
> - `consumer-discovery.md` — checked and synced if it references the pipeline topology
> - `ADR-019` D3 — context note: P is now called by G, not N; the re-embed mechanism is unchanged

Key references:
- [ADR-018b](../adr/ADR-018b-discovery-pipeline-topology-reorder.md) — accepted ADR; Consequences (doc-sync list)
- [ADR-019](../adr/ADR-019-server-semantic-retrieval.md) — D3: P re-embeds query into 768-dim; context note to be added
- [search-pipeline.md](../architecture/search-pipeline.md) — §2.1, §2.2, §2.4 sync targets
- [temporal-workflows.md](../architecture/temporal-workflows.md) — §1.5 sync target
- [consumer-discovery.md](../architecture/consumer-discovery.md) — check and sync if topology referenced

## Scope

- In scope:
  - `search-pipeline.md` §2.1 Stage 3: "N routes; P parses" → "G routes to P for parse".
  - `search-pipeline.md` §2.1 Stage 4: "P (Python AI authority)" owner → "G calls P for embedding, G runs ANN".
  - `search-pipeline.md` §2.2: Per-stage budgets — Stage 3/4 ownership and latency attribution updated.
  - `search-pipeline.md` §2.4: Stale `N → P → G → N` runtime-letter sequence → `N→G→P→G→N`.
  - `temporal-workflows.md` §1.5: Owner annotation "Semantic search (P)" → "(P embeds; G runs ANN)"; function order unchanged.
  - `consumer-discovery.md`: Checked and synced if it references the pipeline topology.
  - `ADR-019` D3: Context note added — P is now called by G, not N; the re-embed mechanism is unchanged.
- Out of scope / non-goals:
  - Code changes (TKT-106t, TKT-106u, TKT-106v, TKT-106w own those).
  - ADR-018b body changes (accepted; body untouched).
  - ADR-018a body changes (amended by reference; body untouched).

## Implementation details

- **Doc-owner rule**: Each doc is synced by its owner in a separate commit. This ticket tracks the syncs but the commits are owned by the respective doc owners.
- **search-pipeline.md §2.1 Stage 3**: The stage table row for Stage 3 is updated. The description changes from "N routes; P parses" to "G routes to P for parse". The stage owner column (if present) is updated to reflect G as the router.
- **search-pipeline.md §2.1 Stage 4**: The stage table row for Stage 4 is updated. The owner/description changes from "P (Python AI authority)" to "G calls P for embedding, G runs ANN". P remains the AI authority (ADR-019 D3 unchanged) — the reorder changes who calls P, not who owns embedding.
- **search-pipeline.md §2.2**: The per-stage budget table is updated. Stage 3 ownership changes from N to G (routing); Stage 4 ownership changes to "G calls P" for the embedding hop. Latency attribution is updated: the embedding round-trip is now G→P (not N→P→G).
- **search-pipeline.md §2.4**: The runtime-letter sequence `N → P → G → N` is updated to `N→G→P→G→N`.
- **temporal-workflows.md §1.5**: The owner annotation for the semantic search function is updated from "(P)" to "(P embeds; G runs ANN)". The function order itself is unchanged — this is an owner annotation, not a stage reorder.
- **consumer-discovery.md**: Checked for pipeline topology references. If found, synced to `N→G→P→G→N`. If no topology reference exists, no change is made.
- **ADR-019 D3**: A context note is added (not a body rewrite) stating that P is now called by G, not N. The re-embed mechanism (P re-embeds query into 768-dim) is unchanged.
- **Interface boundaries**:
  - This ticket owns: the doc edits and the ADR-019 context note.
  - This ticket does NOT own: the code changes, the ADR bodies (except the ADR-019 context note), or the ticket implementations.

## Plan

1. Read `search-pipeline.md` §2.1, §2.2, §2.4 and identify exact lines to change.
2. Edit `search-pipeline.md` §2.1 Stage 3, Stage 4, §2.2 budgets, §2.4 sequence.
3. Read `temporal-workflows.md` §1.5 and identify the owner annotation.
4. Edit `temporal-workflows.md` §1.5 owner annotation.
5. Read `consumer-discovery.md` and check for topology references.
6. If topology referenced, edit `consumer-discovery.md`.
7. Read `ADR-019` D3 and add context note.
8. Run doc-integrity gate.
9. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis; record results in `## Audit`.
10. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-19 | Doc syncs cut as a separate ticket owned by backend-lead | ADR-18b Consequences: "five architecture docs are synced by their owners (separate commits, not this ADR)." The doc syncs are a distinct lane from the code implementation. backend-lead owns the post-acceptance doc syncs per the ADR's Audience section. | Combining with code implementation tickets (rejected: doc syncs are separate commits per the ADR; mixing them with code changes would violate the "separate commits" requirement and the one-logical-change-per-commit rule.). |

## Acceptance criteria

- [ ] AC1: `search-pipeline.md` §2.1 Stage 3 updated to "G routes to P for parse". Pass bar: `grep -n "Stage 3" docs/architecture/search-pipeline.md` shows "G routes to P for parse" (not "N routes; P parses").
- [ ] AC2: `search-pipeline.md` §2.1 Stage 4 updated to "G calls P for embedding, G runs ANN". Pass bar: `grep -n "Stage 4" docs/architecture/search-pipeline.md` shows "G calls P for embedding, G runs ANN" (not "P (Python AI authority)").
- [ ] AC3: `search-pipeline.md` §2.2 per-stage budgets updated for Stage 3/4 ownership. Pass bar: `grep -n "Stage 3\|Stage 4" docs/architecture/search-pipeline.md` (§2.2 section) shows updated ownership and latency attribution.
- [ ] AC4: `search-pipeline.md` §2.4 runtime-letter sequence updated to `N→G→P→G→N`. Pass bar: `grep -n "N.*P.*G.*N\|N→P→G→N\|N → P → G → N" docs/architecture/search-pipeline.md` shows `N→G→P→G→N` in §2.4.
- [ ] AC5: `temporal-workflows.md` §1.5 owner annotation updated to "(P embeds; G runs ANN)". Pass bar: `grep -n "Semantic search" docs/architecture/temporal-workflows.md` shows "(P embeds; G runs ANN)" in §1.5.
- [ ] AC6: `consumer-discovery.md` checked and synced if topology referenced. Pass bar: `grep -n "N.*P.*G\|topology\|pipeline" docs/architecture/consumer-discovery.md` either shows the synced reference or confirms no topology reference exists.
- [ ] AC7: `ADR-019` D3 context note added. Pass bar: `grep -n "ADR-019\|D3" docs/adr/ADR-019-server-semantic-retrieval.md` shows the context note: P is now called by G, not N; re-embed mechanism unchanged.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- The `consumer-discovery.md` sync is conditional — it may not reference the topology at all. If so, AC6 is satisfied by documenting that no topology reference exists.
- The doc-integrity gate may flag other stale references in these docs — those are HISTORICAL-DISCLOSED, not REGRESSION, and should be reported but not rewritten.
