# Ticket: TKT-106m — C2 discovery ↔ ranked-pipeline wiring (NL search box)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Created:** 2026-10-09
- **Linked sessions:** `docs/sessions/2026-10-09.md`
- **Parent:** [TKT-106 Full AI search pipeline implementation (phased, client-first)](TKT-106-search-pipeline-implementation.md) (`in-progress`). **This is `TKT-106m`, a lettered slice of that parent** — cut because no ticket owns the C2↔106 wiring (see Decision log).
- **Depends on:** [TKT-106a Client-side pipeline](TKT-106a-client-pipeline.md) (`in-progress` — envelope/vector contract source); [TKT-051 Client journey implementation](TKT-051-client-journey-impl.md) (`draft`, blocked by TKT-050 — C2 card/contract owner); [Parent TKT-106](TKT-106-search-pipeline-implementation.md) (`in-progress`).
- **References:** [search-pipeline.md](../architecture/search-pipeline.md) (ranked-pipeline stages); [TKT-106a](TKT-106a-client-pipeline.md) (Goal/Scope/ACs — what the pipeline exposes); [TKT-051](TKT-051-client-journey-impl.md) (C2 scope lines 26-34 — what the page owns); [TKT-106g End-to-end integration](TKT-106g-e2e-integration.md) (ACs — what the e2e consumes).

## Goal

Wire the C2 discovery page's natural-language search box to the TKT-106 ranked pipeline: a consumer types a query, the page runs it through the TKT-106a on-device envelope/vector pipeline, posts only the pipeline payload to the server, and renders the ranked results as C2 provider cards — falling back gracefully to TKT-051 direct-supply discovery when the pipeline is unavailable, with tenant scoping passed through from the session and never typed.

## Background / context

Parent [TKT-106](TKT-106-search-pipeline-implementation.md) (`in-progress`) owns the full AI search pipeline. [TKT-106a](TKT-106a-client-pipeline.md) (`in-progress`) owns the on-device NL→envelope→vector pipeline in `@csprng/web` and exposes `runClientPipeline` from `apps/web/src/lib/auth/search-pipeline/client-pipeline.ts` returning `PipelinePayload` (`PIIFilteredText`, `structuredEnvelope`, `int8Vector`, `modelVersion`). [TKT-051](TKT-051-client-journey-impl.md) (`draft`, blocked by TKT-050) owns the booking journey's C1–C4 pages including C2 discovery cards, but its discovery was scoped against direct supply reads, predating the AI pipeline. [TKT-106g](TKT-106g-e2e-integration.md) (`draft`) e2e assumes C2↔106 wiring exists. Nothing owns that wiring — that is this ticket. Supervisor ruling: one ticket, one lane, no fork of 051 or 106a scope.

Grounding at cut time (verified by glob, 2026-10-09): the 106a client module exists (`apps/web/src/lib/auth/search-pipeline/client-pipeline.ts`, `hf-intent-parser.ts`, `reference-phrases.json`, `wasm-parser.ts`, `pii-filter.ts`); the opt-in caller precedent exists (`apps/web/src/app/page-pipeline-demo.tsx`); the session source exists (`apps/web/src/app/api/auth/session/route.ts`); NO discovery/search page exists under `apps/web/src/app` (globs for `*discover*`, `*search*`, `*embed*` return nothing) — so the implementer creates the page file named in AC1, and ACs cite it as implementer-created, never as pre-existing.

## Scope

- In scope:
  - NL search-box component on the C2 discovery surface (implementer creates `apps/web/src/app/discovery/page.tsx` — no such file at cut time).
  - Hookup to the existing 106a `runClientPipeline` (`apps/web/src/lib/auth/search-pipeline/client-pipeline.ts`): query → envelope/vector → server post of the `PipelinePayload` only (zero raw NL).
  - Ranked-results→cards render: server ranked results rendered as provider cards carrying name + availability indicator per the 051 C2 contract.
  - Graceful fallback to 051 direct-supply discovery when the pipeline is unavailable (throw/offline/error → direct path, never a blank page).
  - Tenant-scoping passthrough: `tenant_id` read from the session (`apps/web/src/app/api/auth/session/route.ts`), never typed, never persisted client-side.
- Out of scope / non-goals:
  - 106a internals (PII filter, embedder, intent parser, thresholds, reference phrases — owned by TKT-106a).
  - 051 C1/C3/C4 pages (signup, slot picker, booking, confirmation — owned by TKT-051).
  - Server ranked-pipeline stages (availability search, graph enrichment, rubric ranking — owned by TKT-106c/106d/106e).
  - Payment/deposit path (ADR-007 engine concern, outside both parents).

## Plan

1. frontend-dev: read [TKT-106a](TKT-106a-client-pipeline.md) Goal/Scope/ACs (payload contract: `PIIFilteredText`, `structuredEnvelope`, `int8Vector`, `modelVersion`) and [TKT-051](TKT-051-client-journey-impl.md) Scope lines 26-34 (C2 card contract); pin the exact envelope fields and card shape from those files at implement time, never transcribe on trust.
2. frontend-dev: create `apps/web/src/app/discovery/page.tsx` — NL search box calling `runClientPipeline`, posting only the `PipelinePayload` to the ranked-results endpoint, rendering ranked results as C2 cards.
3. frontend-dev: implement the fallback path (pipeline throw/offline/error → 051 direct-supply discovery render) plus tenant_id passthrough from the session route (no typed tenant input anywhere).
4. frontend-dev: add `apps/web/src/app/discovery/discovery.spec.tsx` covering ranked render, fallback render, and no-typed-tenant (offline/stubbed, no model download, no network).
5. QA gate (owner: frontend-testing + frontend-qa): run the ticket's scoped suite (`npx jest src/app/discovery --silent` from `apps/web`, `npx tsc --noEmit -p tsconfig.json` from `apps/web`, `npx prettier --check` on touched files); record results in `## Audit`.
6. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-10-09 | Cut a new 106-family ticket instead of extending TKT-051 scope | TKT-051 is a frozen `draft` blocked by TKT-050 with its discovery scoped against direct supply reads; widening it mid-block would fork its close bar and tangle two owners. The wiring is pipeline-integration work, so it belongs to the 106 family that owns the pipeline, tracking 051 as a dependency rather than rewriting it. | 051 scope-creep (rejected: mutates a blocked draft's close bar, splits ownership of one file across two lanes) |
| 2026-10-09 | Single dispatch pointer: frontend-lead | The surface is a page plus a client hookup: the search box, the 106a call, the cards render, and the fallback all live in `@csprng/web`. The backend exposes the ranked endpoint but owns none of this slice, so backend is a consumed contract (Tags second), not a dispatch owner. | Dual-owner dispatch (rejected: two closers for one lane violates one-ticket-one-lane; backend-lead dispatch rejected: no server code changes in this slice) |
| 2026-10-09 | Status `draft`: work cannot land yet | Both contracts this slice consumes are unlanded: 106a is `in-progress` (envelope shape may still move) and 051 is `draft` blocked by 050 (C2 card shape may still move). Opening as `open` would claim settled scope over moving deps; `draft` states honestly that implement time starts with re-pinning both contracts. | Status `open` (rejected: implies agreed scope, but neither consumed contract is settled) |

## Acceptance criteria

- [ ] AC1: C2 NL search page exists at `apps/web/src/app/discovery/page.tsx` (implementer creates this file — verified absent at cut time by empty `*discover*`/`*search*` globs under `apps/web/src/app`). Pass bar: `test -f apps/web/src/app/discovery/page.tsx && echo EXISTS` → exit 0, output `EXISTS`.
- [ ] AC2: the page drives queries through the existing 106a pipeline entry `runClientPipeline` in `apps/web/src/lib/auth/search-pipeline/client-pipeline.ts` (exists at cut time). Pass bar: `grep -c "runClientPipeline" apps/web/src/app/discovery/page.tsx` → exit 0, output an integer >= 1.
- [ ] AC3: the page ships only the `PipelinePayload` (`structuredEnvelope` + `int8Vector` + `modelVersion`) to the server — zero raw NL on the wire. Pass bar: `grep -E "JSON.stringify.*(structuredEnvelope|int8Vector)" apps/web/src/app/discovery/page.tsx` → exit 0 (at least one match printed).
- [ ] AC4: ranked server results render as C2 provider cards (provider name + availability indicator per the 051 C2 contract). Pass bar (spec implementer creates at `apps/web/src/app/discovery/discovery.spec.tsx`): `npx jest src/app/discovery --silent` run from `apps/web` → exit 0, all tests pass.
- [ ] AC5: pipeline-unavailable (throw/offline/error) falls back to the 051 direct-supply discovery render — never a blank page. Pass bar: `npx jest src/app/discovery -t "fallback" --silent` run from `apps/web` → exit 0, the fallback case passes.
- [ ] AC6: `tenant_id` is passed through from the session (`apps/web/src/app/api/auth/session/route.ts`, exists at cut time) and is never a typed input on the page. Pass bar: `grep -Ei "<input[^>]*tenant|useState.*tenantId|tenant.*<input" apps/web/src/app/discovery/page.tsx; test $? -eq 1 && echo NO_TYPED_TENANT` → exit 0, output `NO_TYPED_TENANT`.
- [ ] AC7: static gates green on all touched files. Pass bar: `npx tsc --noEmit -p tsconfig.json` run from `apps/web` → exit 0; `npx prettier --check src/app/discovery/page.tsx src/app/discovery/discovery.spec.tsx` run from `apps/web` → exit 0, `All matched files use Prettier code style!`.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
test -f apps/web/src/app/discovery/page.tsx && echo EXISTS
grep -c "runClientPipeline" apps/web/src/app/discovery/page.tsx
grep -E "JSON.stringify.*(structuredEnvelope|int8Vector)" apps/web/src/app/discovery/page.tsx
npx jest src/app/discovery --silent
npx jest src/app/discovery -t "fallback" --silent
grep -Ei "<input[^>]*tenant|useState.*tenantId|tenant.*<input" apps/web/src/app/discovery/page.tsx; test $? -eq 1 && echo NO_TYPED_TENANT
npx tsc --noEmit -p tsconfig.json
npx prettier --check src/app/discovery/page.tsx src/app/discovery/discovery.spec.tsx
node scripts/gate-doc-integrity.mjs
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | frontend-testing | QA gate: `npx jest src/app/discovery --silent` (from `apps/web`) | <exit 0 + pass count> |
| <YYYY-MM-DD> | frontend-qa | Static gate: `npx tsc --noEmit -p tsconfig.json` + `npx prettier --check` (from `apps/web`) | <exit 0, no findings> |
| <YYYY-MM-DD> | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | frontend-lead | Close verdict + commits: `<full SHA> <subject>` | <ACs x/7 ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **051 draft drift:** C2 card shape may move while 051 stays `draft` blocked by 050. This wiring tracks 051 (re-pin the card contract at implement time from [TKT-051](TKT-051-client-journey-impl.md) Scope lines 26-34) and reconciles any drift at [TKT-106g](TKT-106g-e2e-integration.md) e2e, which consumes this slice.
- **106a envelope shape unlanded:** 106a is `in-progress`; the exact `PipelinePayload`/envelope fields must be pinned at implement time from [TKT-106a](TKT-106a-client-pipeline.md) and `apps/web/src/lib/auth/search-pipeline/client-pipeline.ts` as read then — never transcribed on trust from this ticket's prose.
- **Ranked endpoint contract:** the server ranked-results endpoint shape is owned outside this slice; if it is unsettled at implement time, the implementer records the assumed shape in this ticket's Decision log with a dated row and falls back to direct-supply render until it settles — no invented API pins in code.
- **Workspace is dirty with other slices' work; stage only owned files.**
