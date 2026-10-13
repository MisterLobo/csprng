# Ticket: End-to-end integration + live proof (search pipeline)

- **Type:** feature
- **Tags:** backend, security, frontend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Parent ticket:** [TKT-106](./TKT-106-search-pipeline-implementation.md) (full search pipeline implementation, `in-progress`)
- **Depends on:** [TKT-106a](./TKT-106a-client-pipeline.md) (`in-progress` — 2 ACs deferred to [TKT-106i](./TKT-106i-benchmark-spike.md); dependency RELAXED, see Decision log), [TKT-106b](./TKT-106b-server-semantic-retrieval.md) (`done`), [TKT-106c](./TKT-106c-availability-search-engine.md) (`done` — schedule/availability engine), [TKT-106d](./TKT-106d-graph-relation-enrichment.md) (`done` — in-process Go enrichment module), [TKT-106e](./TKT-106e-rubric-ranking-composition.md) (`done` — pure-Go rubric ranking), [TKT-106j](./TKT-106j-semantic-retrieval-grpc-server.md) (`done` — Go/core `SemanticRetrieval` gRPC server)
- **Topology resolved per:** [ADR-018a](../adr/ADR-018a-search-enrichment-placement.md) (accepted 2026-10-09; D2 — enrichment is a versioned IN-PROCESS Go module, no enrichment server, no R client, no gRPC boundary around that stage)
- **References:** [search-pipeline.md](../architecture/search-pipeline.md) (stages + budgets), [consumer-discovery.md](../architecture/consumer-discovery.md) §1 (five-rule contract), [proto/csprng/search/v1/search.proto](../../proto/csprng/search/v1/search.proto)

## Goal

Full pipeline integration test and live user-run proof. Register a consumer → search NL → ranked results → book provider. Verify the complete flow from client-side intent parsing through server-side ranking, with tenant scoping verified at every stage.

## Background / context

The pipeline was built as four independent Go modules under `apps/core/internal/`, each of which landed and closed on its own ACs:

| Module | Package | Owning ticket | Status |
| ------ | ------- | ------------- | ------ |
| Schedule / availability engine | `apps/core/internal/schedule/` | [TKT-106c](./TKT-106c-availability-search-engine.md) | `done` |
| Graph/relation enrichment (in-process Go, per ADR-018a D2) | `apps/core/internal/enrich/` | [TKT-106d](./TKT-106d-graph-relation-enrichment.md) | `done` |
| Rubric ranking composition | `apps/core/internal/ranking/` | [TKT-106e](./TKT-106e-rubric-ranking-composition.md) | `done` |
| `SemanticRetrieval` gRPC server | `apps/core/internal/grpc/pb/csprng/search/v1/` + server wiring | [TKT-106j](./TKT-106j-semantic-retrieval-grpc-server.md) | `done` |

**What is missing is composition.** No orchestrator exists: there is no `apps/core/internal/pipeline/` package at HEAD, no single call path that runs retrieval → availability → enrichment → ranking in order, and therefore no test that exercises the four modules as one pipeline rather than four green parts. The parent [TKT-106](./TKT-106-search-pipeline-implementation.md) Phase 8 map names exactly this gap ("N green parts passing as a working whole"), and the template's subticket rule is explicit that children-closed never closes a parent — the composed-behavior proof on a real venue is what this ticket exists to produce.

This ticket therefore wires the four modules into a single call path, proves it end-to-end (including cross-tenant isolation at every stage and the zero-text invariant at the server boundary), and records the live user-run proof. It adds no new pipeline stage and redefines no module's contract.

## Scope

- In scope:
  - A new orchestrator package (`apps/core/internal/pipeline/`, implementer-created) that composes the four landed modules into one call path: semantic retrieval → availability filter → graph enrichment (in-process Go) → rubric ranking
  - Full pipeline NL → ranked results → booking flow works end-to-end
  - Tenant scoping verified at every stage (no cross-tenant bleed)
  - Zero free-form text reaches the server (verified by a repository grep over the pipeline and stage packages)
  - Register → search → rank → book flow complete
  - Live user-run proof recorded (Playwright spec driving a real browser against the running web app)
  - TKT-106a ACs that are `done` are exercised by this ticket's AC1; 106a's 2 deferred ACs (latency budget, benchmark gap) are OUT of scope here — see Decision log
  - `go test`, `npx jest`, `npx playwright`, `go vet`, prettier all green on the scoped packages
- Out of scope / non-goals:
  - New features (this is integration + proof, not implementation)
  - Any change to a landed module's contract, weights, or fallback semantics (106c/106d/106e/j own those)
  - Rust/cargo test surface: enrichment is in-process Go per ADR-018a D2, so `cargo clippy` / `cargo test` are NOT this ticket's bars (Rust client work is owned by [TKT-106a](./TKT-106a-client-pipeline.md))
  - TKT-106a's 2 deferred ACs — latency budget and the real-user benchmark accuracy gate — owned by [TKT-106i](./TKT-106i-benchmark-spike.md)
  - Vendor/model pins (deferred to ADR)
  - Voice/STT input surface (TKT-011 deferred; tokenizer string-input keeps it pluggable)
  - Ranking-side privacy mechanisms (deferred to dedicated privacy ADR)
  - [TKT-106f](./TKT-106f-observability-audit.md) observability/audit/delivery — still `draft`, consumed as a contract, not implemented here

## Pipeline flow

```
CLIENT (@csprng/web):
  raw NL → PII/safety filter → intent parser → taxonomy tokens → embedder → int8_vector
  → ship {envelope, int8_vector, model_version}

SERVER (N → P → G → N — enrichment as in-process Go module inside G per ADR-018a, R out of v1 request path):
  ANN retrieval → availability filter → graph enrichment (Go module) → rubric ranking → audit → encrypt → client
```

## Plan

1. backend-dev: build the orchestrator package `apps/core/internal/pipeline/` — one call path that composes the four landed modules (retrieval → availability → enrichment → ranking) with explicit stage ordering and per-stage error envelopes; land the orchestrator suite bar (AC1)
2. backend-dev: wire the stages — call the landed `schedule`, `enrich`, `ranking` and `SemanticRetrieval` gRPC entry points from the orchestrator; thread the authenticated TenantContext through every stage; land the full-flow and tenant-scoping bars (AC2, AC4)
3. backend-dev: land the integration tests — register → search → rank → book end-to-end, the cross-tenant negative on the sanctioned venue (port 15432), the zero-free-form-text grep bar, and the Playwright live-run spec (AC3, AC5, AC6)
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite
   with coverage (`go test ./... -coverprofile=coverage.out`,
   `go tool cover -func=coverage.out`) and static analysis
   (`go vet ./...`); record results in `## Audit`.
5. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits
   landed, QA green cited from `## Audit`; record the close verdict +
   commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-14 | Promotion review returned HOLD; this pass applies the structural fix set | The 2026-10-14 promotion review of this `draft` found it undispatched rather than merely unfinished: it carried no `## Background / context`, no `## Plan`, no `## Decision log`, and no `## Audit`, so the template's own order could not be read off it; its ACs were prose outcomes with no command and no pass bar, which the AC standard forbids because a bar with no expected output cannot fail; the header carried no `Agents (lifecycle):` roster and a multi-owner `Responsible agent:` line, so no single agent was accountable for the next action; and one bar named `cargo clippy`, which proves nothing in a slice whose stages are Go per ADR-018a D2. Every blocker is discharged in this pass and the Status stays `draft` for re-review, because promotion is the reviewer's verdict to give, not this lane's to self-issue | Promoting to `open` in the same pass (rejected: the ticket's job is to make the promotion bar satisfiable, and self-issuing the verdict removes the check that caught these blockers); deleting the orphan sections instead of restoring template order (rejected: the pipeline-flow diagram and the pre-existing-failure note are correct content and stay) |
| 2026-10-14 | Single dispatch pointer: `backend-lead` (was: `all (architect, backend-lead, frontend-lead, backend-dev, backend-testing, backend-qa)`) | The header field carries exactly one meaning under the template: the single agent accountable for the ticket's NEXT action. Every module this ticket composes is a Go package under `apps/core/internal/`, and the four owning tickets (106c/106d/106e/106j) all closed with backend-lead as responsible agent, so the integration slice sits inside that same lane and a six-name line named nobody. The full attribution roster lives in the new `Agents (lifecycle):` field instead | Leaving the multi-owner line (rejected: a dispatch pointer that names six agents cannot be dispatched to one); making it `architect` (rejected: the architecture is settled by ADR-018a — this is wiring, not a boundary decision); frontend-lead (rejected: the client half is consumed as a contract via 106a, and no `apps/web` source is authored here) |
| 2026-10-14 | TKT-106a dependency RELAXED: only its `done` ACs are exercised here; its 2 deferred ACs are out of scope | [TKT-106a](./TKT-106a-client-pipeline.md) is `in-progress` at HEAD with 2 unticked AC boxes (latency budget unmeasured; real-user benchmark accuracy unverified) and both are explicitly deferred to [TKT-106i](./TKT-106i-benchmark-spike.md) — not waived. Reading the dependency as "106a must be `done`" would block this ticket on work its own owner has routed elsewhere, and the template forbids an AC that is satisfiable only by another ticket's future state. The composition proof does not need those two numbers: AC1 runs the full pipeline including the client output path, so every 106a AC that IS landed gets exercised, and the two that are not are named as out of scope rather than silently implied. This ticket does NOT claim 106a is done, and AC6 asserts that | Hard-blocking on 106a `done` (rejected: blocks on TKT-106i's work, which 106a's own owner deferred); treating the 2 open ACs as waived (rejected: only 106a's owner may waive its bars, and they are marked deferred-not-waived there); dropping the 106a dependency entirely (rejected: AC1's flow starts at the client pipeline, so the dependency is real and must stay named) |
| 2026-10-14 | AC8 Rust bar replaced: `cargo clippy` → `go vet` over the four stage packages | ADR-018a D2 settled that enrichment is a versioned IN-PROCESS Go module — there is no enrichment server, no R client, and no gRPC boundary around that stage — and [TKT-106d](./TKT-106d-graph-relation-enrichment.md) recorded the rescope that rewrote every R-side bar to a Go bar. A `cargo clippy` bar in this ticket would therefore be green against absent code, which is the vacuous-green failure mode the template's AC standard exists to prevent. The Rust surface that does exist (the parser crate) is owned by [TKT-106a](./TKT-106a-client-pipeline.md), not by this integration slice, and is not re-run here | Keeping `cargo clippy` as an advisory extra bar (rejected: an advisory bar on a crate this ticket does not touch still reads as a claim about this slice); running `cargo clippy` on the whole workspace (rejected: outside the scoped packages, and it would gate a Go integration slice on a Rust lane's state) |
| 2026-10-14 | Every AC rewritten to carry its own command and expected output | The pre-fix ACs stated outcomes ("works end-to-end", "verified via tests + packet inspection") with no command and no pass bar, so any agent could report green without running anything and no reviewer could falsify the claim. The rewrite keeps the same outcomes but binds each to a runnable bar — a package-scoped `go test`, a repository `rg` with its expected exit code, or a named Playwright/Jest invocation — so each box is satisfiable only by pasting a real result | Leaving the prose ACs (rejected: unverifiable by construction — the exact defect the review raised); replacing them with a single umbrella suite bar (rejected: one bar cannot localize a failure to a stage, and the template requires one checkable outcome per AC) |
| 2026-10-14 | `Tags:` trimmed to three (`backend, security, frontend`) | The template and the ticket index both cap tags at three from a shared area vocabulary, and the pre-fix line carried five (`backend, frontend, security, docs, e2e`), two of which (`e2e`, and `docs` as a fourth) are outside the cap — `e2e` is not in the vocabulary at all. The kept three name the real surfaces: a Go integration slice (backend), tenant isolation at every stage (security), and a client-path live proof (frontend) | Keeping five tags (rejected: violates the cap the index mirrors, and the index row would have to be re-synced); dropping `security` (rejected: the cross-tenant negative is a load-bearing AC, so the tag is not decoration) |
| 2026-10-14 | AC7's web-unit bar carries its working directory, and AC9's prettier bar is disclosed as a no-op | Both were verified against the tree rather than assumed, and both corrections came out of that check. `apps/web/jest.config.cts` is built with `nextJest({ dir: './' })`, so `npx jest --config apps/web/jest.config.cts` from the repo root exits 1 with "Couldn't find any `pages` or `app` directory" — a bar that names the config by repo-relative path but omits the cwd fails for a reason unrelated to the suite, so the cwd is written into the bar. Separately, `/docs/tickets/` is in `.prettierignore`, so `prettier --check docs/tickets/TKT-106g-e2e-integration.md` passes unconditionally and proves nothing about this ticket's formatting; the bar is kept because it is the one the review asked for, but its no-op status is stated in-line so no close verdict cites it as evidence of anything | Dropping AC9 (rejected: a reviewer asked for the bar, and removing it would look like hiding the finding); leaving AC7's cwd implicit (rejected: the failure mode is a red bar that blames the suite for a config-path mistake, which is exactly the unactionable evidence the AC standard forbids); silently keeping the prettier bar (rejected: a bar that cannot fail must not read as a bar that passed) |

## Acceptance criteria

Every AC names its own pass bar: the exact command and the expected output or exit code. Run Go commands from the repository root (the `go.work` at root resolves `./apps/core`). AC3's `rg` path list includes `apps/core/internal/pipeline/`, which the implementer creates in Plan step 1 — `rg` exits **2** on a missing path, and exit 2 is a FAIL, never a pass.

- [ ] AC1: The four landed modules are composed into one call path and the orchestrator suite is green — a new `apps/core/internal/pipeline/` package wires retrieval → availability → enrichment → ranking in order. Pass bar: `go test ./apps/core/internal/pipeline/... -v -count=1` → exit 0, all tests pass (no skips reported).
- [ ] AC2: Cross-tenant isolation negative, NON-SKIPPABLE, on the sanctioned venue (port 15432, never 5432): a second tenant running the same query never sees the first tenant's candidates at any stage. Pass bar: `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./apps/core/internal/pipeline/... -run TestTenantScoping -v -count=1` → exit 0, zero cross-tenant rows applied; the test calls `t.Fail` on a missing venue (no `t.Skip` path exists).
- [ ] AC3: Zero free-form text reaches the server — no raw/free-text field exists anywhere in the composed call path or the stage packages. Pass bar: `rg -ri 'raw_text|query_text|search_text|free_text|raw_query' apps/core/internal/pipeline/ apps/core/internal/enrich/ apps/core/internal/ranking/ apps/core/internal/schedule/` → exit 1 (zero hits). Exit 2 (a path in the list does not exist) is a FAIL, not a pass.
- [ ] AC4: Register → search → rank → book completes end-to-end through the orchestrator. Pass bar: `go test ./apps/core/internal/pipeline/... -run TestFullPipeline -v -count=1` → exit 0, the register → search → rank → book flow test passes.
- [ ] AC5: Live user-run proof recorded as a runnable browser spec at `apps/web-e2e/src/search-pipeline/client-pipeline.spec.ts` — the existing file at that path is a framework stub (5 tests, all marked `[verify]`, gated on the full production pipeline); the implementer extends it with the live-run case (consumer types NL → ranked providers render → books). Pass bar: `npx playwright test src/search-pipeline/client-pipeline.spec.ts --project=chromium --reporter=line` run from `apps/web-e2e` → exit 0, all tests pass, including the named live-run case.
- [ ] AC6: TKT-106a is NOT claimed done, and its 2 deferred ACs stay out of scope. Pass bar: `grep -n "in-progress" docs/tickets/TKT-106a-client-pipeline.md` → exit 0, at least one match printed (106a still `in-progress`); and `grep -c "^- \[ \]" docs/tickets/TKT-106a-client-pipeline.md` → exit 0, output an integer >= 1 (its open AC boxes are still open).
- [ ] AC7: Full scoped suite green across server, web unit, and web e2e. Pass bars (all three): `go test ./apps/core/internal/pipeline/... ./apps/core/internal/enrich/... ./apps/core/internal/ranking/... ./apps/core/internal/schedule/... -count=1` → exit 0; `npx jest --config jest.config.cts` run **from `apps/web`** → exit 0, all suites pass; `npx playwright test src/search-pipeline/` run **from `apps/web-e2e`** → exit 0, all tests pass. (The web jest config is `apps/web/jest.config.cts`, built with `nextJest({ dir: './' })` — it must be invoked from `apps/web`, or through the nx target. The same command from the repo root fails with "Couldn't find any `pages` or `app` directory", so the cwd is part of the bar, not a convenience.)
- [ ] AC8: Static analysis clean on the four stage packages (Go; Rust clippy is owned by TKT-106a, not this ticket). Pass bar: `go vet ./apps/core/internal/pipeline/... ./apps/core/internal/enrich/... ./apps/core/internal/ranking/... ./apps/core/internal/schedule/...` → exit 0, zero output.
- [ ] AC9: Prettier clean. Pass bar: `npx prettier --check docs/tickets/TKT-106g-e2e-integration.md` → exit 0. **Disclosure:** `/docs/tickets/` is listed in `.prettierignore`, so this bar is a no-op by construction and passes for any ticket byte sequence; the load-bearing formatting bar is the same command against each touched non-ignored file (e.g. any `.ts`/`.tsx` spec added under `apps/web-e2e/src/`).
- [ ] AC10: Status and index updated at close. Pass bars: `grep -n "^\- \*\*Status:\*\* done" docs/tickets/TKT-106g-e2e-integration.md` → exit 0 after the close commit; `grep -n "TKT-106g" docs/tickets/README.md` → exit 0, the row's Status cell reads `done` (the index is owned by project-manager / the Supervisor and is mirrored in the same pass, never edited by this lane mid-flight).

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
go test ./apps/core/internal/pipeline/... -v -count=1
CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable \
  go test ./apps/core/internal/pipeline/... -run TestTenantScoping -v -count=1
rg -ri 'raw_text|query_text|search_text|free_text|raw_query' \
  apps/core/internal/pipeline/ apps/core/internal/enrich/ apps/core/internal/ranking/ apps/core/internal/schedule/
go test ./apps/core/internal/pipeline/... -run TestFullPipeline -v -count=1
go test ./apps/core/internal/pipeline/... ./apps/core/internal/enrich/... \
  ./apps/core/internal/ranking/... ./apps/core/internal/schedule/... -count=1
go vet ./apps/core/internal/pipeline/... ./apps/core/internal/enrich/... \
  ./apps/core/internal/ranking/... ./apps/core/internal/schedule/...
npx jest --config jest.config.cts          # from apps/web (nextJest dir: './')
(cd apps/web-e2e && npx playwright test src/search-pipeline/client-pipeline.spec.ts --project=chromium --reporter=line)
(cd apps/web-e2e && npx playwright test src/search-pipeline/)
npx prettier --check docs/tickets/TKT-106g-e2e-integration.md
```

Venue note: the cross-tenant negative uses the sanctioned scratch Postgres on **port 15432** (role `csprngtest_app`, database `csprngtest`). Port 5432 is the durable cluster and asserts nothing — PostgreSQL never evaluates an RLS policy for a superuser or `BYPASSRLS` role. Probe 15432 before concluding the venue is down; a closed port normally means the pod is not scheduled.

## Audit (QA result + close-out)

This table is filled by the QA gate during implementation — the rows below are the planned gates, not evidence of runs that have happened. No row is written until its command has actually been run.

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | — | Planned: QA gate on the scoped Go suite with coverage | filled at implementation |
| — | — | Planned: QA gate on `npx jest --config apps/web/jest.config.cts` + the Playwright live-run spec | filled at implementation |
| — | — | Planned: static gate `go vet` over the four stage packages | filled at implementation |
| — | — | Planned: doc-integrity gate (FINAL gate, read-only) | filled at implementation |
| — | — | Planned: lead close verdict + full commit SHAs | filled at implementation |

## Files touched (TKT-106g)

Filled at close, one row per file, each with the full 40-character commit SHA that introduced it. No SHA, no traceability; no traceability, no close.

| Path | Description | Commit |
| ---- | ----------- | ------ |
| `docs/tickets/TKT-106g-e2e-integration.md` | Ticket promotion fix set (structure, AC bars, dependency relaxation) | pending — filled at close |

## Risks / open questions

- **Live user-run proof** requires the web app running on `localhost:3000` (the Playwright `webServer` auto-starts `npx nx run @csprng/web:dev`) and the core pipeline reachable behind it. If the full stack cannot be brought up, record the missing path and stop — do not substitute a stub render for the live-run proof.
- **TKT-106f (`draft`)** owns observability, audit records, and encrypted delivery. This ticket consumes that contract and does not implement it; the audit/delivery stages are not exercised end-to-end here.
- **TKT-106a (`in-progress`)** — 2 ACs (latency budget, real-user benchmark accuracy) are deferred to [TKT-106i](./TKT-106i-benchmark-spike.md) and are out of scope for this ticket (Decision log 2026-10-14). 106a's landed ACs are exercised via AC1; this ticket never claims 106a is done.
- **Workspace is dirty with other slices' work; stage only owned files** — path-scoped `git add -- <paths>` with every path named explicitly. Never `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore`, or `git reset --hard`.
- **Pre-existing failures** in the umbrella suite (server×6, models×1, journey panic×1) — recorded, not waived; this ticket's gates are scoped to the search pipeline packages only.
- **`apps/core/internal/pipeline/` does not exist at HEAD** — AC1, AC2, AC4, and the AC3/AC8 path lists depend on Plan step 1 creating it. Until it lands, those bars fail for the honest reason (package or path absent); `rg` on a missing path exits 2, which is a FAIL.
