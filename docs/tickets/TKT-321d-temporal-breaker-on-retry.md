<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Temporal breaker on top of Temporal retry

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, architecture
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`
- **Parent ticket:** [TKT-321](TKT-321-breakers-backoffs-retries-parent.md)

## Goal

The Temporal-backed provisioning workflow (`apps/core/internal/journey/provision_workflow.go:135-177,232`) gains a breaker layered on top of Temporal's own retry policy, so a persistently failing activity fast-fails the workflow start instead of retrying indefinitely against a dead dependency.

## Background / context

Anchors: `provision_workflow.go:135-177` (workflow/activity definitions) and `:232` (retry policy site). §2 retries table gives Temporal activity `MaximumAttempts = 5`, `InitialInterval = 1s`, `MaximumInterval = 30s` — Temporal retry exists, but there is no breaker above it, so a persistently failing dependency is retried to exhaustion on every workflow.

## Scope

- In scope:
  - A breaker around the Temporal client/workflow-start call path at `provision_workflow.go:135-177,232`, composed so Temporal's activity retry stays inner and the breaker is outer.
  - A test proving a persistently failing activity fast-fails rather than exhausting all attempts on every workflow.
- Out of scope / non-goals:
  - Changing Temporal's retry policy values (MaximumAttempts/InitialInterval/MaximumInterval) — §2 decides them; this child layers above, never retunes.
  - The activities' own logic and the saga choreography — untouched.
  - Other Temporal workflows beyond `provision_workflow.go` — only if they share the same call path; named in the decision log either way.

## Implementation details

- **Composition:** breaker (outer) + Temporal retry (inner) — the same outer/inner rule as `resilience/doc.go`, applied to a Temporal client instead of an HTTP client. This ticket owns the `provision_workflow.go` wiring; Temporal owns the retry policy and it is not modified.
- **Breaker config:** name `temporal-provision`; §2 thresholds (5 failures/10s, 30s reset) unless the decision log shows the Temporal attempt cadence (1s initial) makes the 10s window unmeasurable — in which case the window is restated with reasoning, never silently changed.
- **Fast-fail surface:** an open breaker returns a typed error the caller can distinguish from a Temporal activity failure (a new sentinel error, named in the decision log).

## Plan

1. Wrap the Temporal call path at `provision_workflow.go:135-177,232` with the breaker, keeping Temporal retry inner.
2. Add the fast-fail test (persistent activity failure → breaker opens → workflow start fast-fails).
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Breaker is outer, Temporal retry is inner. | The inner retry absorbs transient activity failures; the outer breaker only opens when retry is persistently exhausted — the same composition rule the resilience package documents, applied to Temporal. | Replacing Temporal retry with the breaker (REJECTED: Temporal retry is the decided §2 policy and the workflow's durability contract depends on it); breaker only, no Temporal retry (REJECTED: same reason). |
| 2026-11-06 | Retry values are not retuned in this ticket. | §2 fixes MaximumAttempts=5, 1s/30s; a breaker layered above needs no retune, and retuning would be a second, unowned decision inside this lane. | Retuning retry to make the breaker trip sooner (REJECTED: that is a §2 policy change, not a breaker change). |

## Acceptance criteria

- [ ] AC1: **The Temporal call path carries the breaker.** Pass bar: `rg -n "resilience\.Do|temporal-provision" apps/core/internal/journey/provision_workflow.go` → exit 0.
- [ ] AC2: **Temporal retry values unchanged.** Pass bar: `rg -n "MaximumAttempts|InitialInterval|MaximumInterval" apps/core/internal/journey/provision_workflow.go` shows the §2 values (5, 1s, 30s) → exit 0.
- [ ] AC3: **Behaviour: persistent failure fast-fails.** Pass bar: `go test ./internal/journey/... -run 'Breaker' -count=1` → exit 0.
- [ ] AC4: **Toolchain clean.** Pass bar: `go build ./... && go vet ./...` scoped to `apps/core` → exit 0.

## Verification

```
<command 1>  → <exit 0 + summary>
```

## Files touched (TKT-321d)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-321d-temporal-breaker-on-retry.md` | The cut — Temporal breaker on top of Temporal retry | `pending` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-06 | project-manager (cutter) | The cut — Temporal breaker on top of Temporal retry | **No code was written and no test suite was run** — a `draft` ticket whose AC bars are RED BY DESIGN until implemented. |

## Risks / open questions

- **The 10s breaker window vs the 1s retry cadence** is the one real open question; the decision log must show the window is measurable against the cadence, or restate it with reasoning.
