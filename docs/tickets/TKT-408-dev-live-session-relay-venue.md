<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Dev: allow live-session relay/consumer on an unqualified RLS venue (production stays fail-closed)

- **Type:** patch
- **Priority:** P2
- **Tags:** backend, security, devops
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); security (review, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Depends on:** [TKT-207ab](TKT-207ab-live-session-trigger-consumer.md) (relay/consumer, done), [ADR-052](../adr/ADR-052-live-session-ownership.md) D9 "Boot posture and fail-closed when NATS/JetStream is unavailable" (boot posture, `accepted`), [ADR-051](../adr/ADR-051-live-session-workflow.md) D1 (the workflow, not the consumer, writes the first `tenant.sessions` row, `accepted`)
- **Depended on by:** none yet

## Goal

In non-production venues the live-session relay/consumer boots on the existing dev bootstrap (superuser/BYPASSRLS) database role and drains confirmed-booking outbox rows into `LiveSessionWorkflow` starts, exactly as the ProviderActivation consumer already does. Production keeps the [ADR-052](../adr/ADR-052-live-session-ownership.md) D9 fail-closed boot assertion byte-for-byte: a superuser/BYPASSRLS venue still produces a fatal boot refusal. The change is **boot posture only** — no runtime tenant-isolation guard, RLS checker, env name, outbox, job or workflow byte changes.

## Requirements

- **R1 — Non-prod skips only venue qualification.** With `production=false`, `liveSessionBootReason` returns an empty reason for a superuser or BYPASSRLS venue: the `db.CheckRLSVenue` measurement and its role verdicts are not evaluated. The nil-DB and empty-NATS checks still run first in every venue. Supersedes: ADR-052 D9 (`docs/adr/ADR-052-live-session-ownership.md:75`) non-prod venue posture, via user ruling 2026-11-27 (by-addition architect disclosure owed before implementation; production half of D9 intact).
- **R2 — Production venue refusal is unchanged.** With `production=true`, the same superuser/BYPASSRLS venue yields a non-empty refusal reason, and `startLiveSessionTrigger` still treats any non-empty reason as a fatal boot refusal. Supersedes: none (preserves ADR-052 D9 production posture).
- **R3 — Universal guards stay universal.** A nil database handle and a blank NATS URL each produce a non-empty refusal reason in **both** modes, before any venue measurement. Supersedes: none.
- **R4 — Only the boot decision changes.** `startLiveSessionTrigger` passes its already-computed `production` value into the reason function; in non-prod a clean reason lets execution reach `deps.runRelay` / `deps.runConsumer`, in prod the fatal path still refuses. No runtime tenant-scoped write guard, RLS policy, env name, or ProviderActivation code is altered. Supersedes: none.

## Background / context

The corpus has a boot-posture asymmetry between two sibling relay/consumer lanes:

- [`startProviderActivated`](../../apps/core/internal/server/provider_activated.go#L91) (`apps/core/internal/server/provider_activated.go:91-118`) checks only a nil DB handle and a blank NATS URL, then starts its relay/consumer. It never calls `db.CheckRLSVenue`, so it works in the dev venue.
- [`startLiveSessionTrigger`](../../apps/core/internal/server/live_session_trigger.go#L932) (`apps/core/internal/server/live_session_trigger.go:932-959`) calls [`liveSessionBootReason`](../../apps/core/internal/server/live_session_trigger.go#L893) at `:959`. That function (`live_session_trigger.go:893-917`) measures the connecting role via `db.CheckRLSVenue` (`:900-908`) and refuses superuser at `:910-911` and BYPASSRLS at `:913-914` — even in dev. The dev DSN's bootstrap role is superuser/BYPASSRLS ([ADR-052](../adr/ADR-052-live-session-ownership.md) D4/D9; `apps/core/internal/db/rls.go:148-152`), so non-prod takes the warn-and-skip branch at `live_session_trigger.go:955` and never reaches the relay/consumer start at `:984-999`.

User ruling recorded verbatim on 2026-11-27: **"why not just allow it in dev"**, following the earlier **"the ProviderActivation consumer is working so why this one would not"**. The user accepts dev running on the bootstrap role, as ProviderActivation already does. The production assertion is explicitly retained.

Observed consequence: the `tenant.booking_confirmed_outbox` row written by the landed TKT-207ab chain stays `processed=false` and no `LiveSessionWorkflow` is started in dev. The outbox write, tenant context, durable job and workflow code are correct and unchanged; only the boot gate stops the lane from running.

The full diagnosis is in [`docs/sessions/2026-11-27.md`](../sessions/2026-11-27.md) (live-session relay/workflow liveness section). [TKT-207ab](TKT-207ab-live-session-trigger-consumer.md) (done) owns the relay/consumer; [ADR-052](../adr/ADR-052-live-session-ownership.md) D9 owns the fail-closed production posture; [ADR-051](../adr/ADR-051-live-session-workflow.md) D1 (workflow is first writer) is preserved.

## Scope

- In scope:
  - `apps/core/internal/server/live_session_trigger.go` — add the `production bool` parameter to `liveSessionBootReason`, gate only the venue-measurement block on it, and pass the already-computed `production` value at the `:959` call site.
  - `apps/core/internal/server/live_session_trigger_test.go` — add the six named hermetic tests pinned by AC1–AC6 and update the existing direct callers of `liveSessionBootReason` (`:443`, `:449`, `:455`) for the new argument, keeping their production assertions green.
  - The owed by-addition [ADR-052](../adr/ADR-052-live-session-ownership.md) D9 disclosure and the owed TKT-207ab decision-log note are **deliverables of other lanes**, not edits made in this ticket's implementation slice — see `## Prerequisites` and the Decision log.
- Out of scope / non-goals:
  - Production posture: ADR-052 D9's production half, the fatal path at `live_session_trigger.go:949-954`, and the superuser/BYPASSRLS verdicts under `production=true` are unchanged.
  - `startProviderActivated` / `provider_activated.go` — no code, no posture change, no new symmetry patch there.
  - RLS venue provisioning, `apps/core/.env`, DSN roles, `provision-rls-venue.sh`, the `pgtest` venue, and any change to `db.CheckRLSVenue` itself.
  - Runtime tenant-scoped write guards: `SET LOCAL search_path`, `app.current_tenant`, `current_schema()` verification, F3 deny-on-mismatch, outbox write, job creation and workflow start are byte-identical.
  - New environment names, opt-in flags, config fields, reason strings or log messages; `isProductionEnvironment` stays as-is.
  - [ADR-051](../adr/ADR-051-live-session-workflow.md) D1 and any edit to ADR-052 in this ticket's slice; TKT-207ab's `done` record and code.
- Interface boundaries (what this ticket owns vs. what its dependencies own):
  - `db.CheckRLSVenue` / `db.RLSVenueQuerier` / `db.RLSVenue` / `db.ErrRLSVenueUnqualified` (owned by `apps/core/internal/db/rls.go`, unchanged): this ticket only decides **whether** the boot gate calls the checker; it never changes the checker, the venue model, the error class or its message.
  - `liveSessionTriggerDeps.rlsCheck` (owned by TKT-207ab, landed): this ticket consumes the existing `func(context.Context, db.RLSVenueQuerier) (db.RLSVenue, error)` seam and its fake checker; no new seam or adapter is introduced.
  - `isProductionEnvironment` (owned by `apps/core/internal/server/availability_wiring.go:151-157`, unchanged): consumed as-is — `prod`, `production`, `staging` are production; every other value is non-prod. No env var is added or renamed.
  - `refuse` closure / `liveSessionFatal` / logger seam (owned by TKT-207ab, landed): production fatal (`live_session_trigger.go:952`) and non-prod warn (`:955`) stay byte-identical; only the set of reasons reaching them changes.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. Boot Core in the dev venue with `Env` set to a non-production value, a NATS URL configured, and the default DSN connecting as the bootstrap role that is superuser and has BYPASSRLS (`apps/core/internal/db/rls.go:148-152`).
2. Confirm a booking so TKT-207ab's same-transaction writer emits one `tenant.booking_confirmed_outbox` row with `processed=false`.
3. Observe the boot log and the absence of `server: live.session relay+consumer starting`; check Temporal for the expected `LiveSessionWorkflow` and re-read the outbox row.

**Expected:** the relay/consumer starts in dev, drains the outbox row and starts the workflow (the ProviderActivation behavior).

**Actual:** the boot log carries the exact line `WARN server: live.session relay/consumer skipped {"reason":"RLS venue unqualified"}` — emitted at `live_session_trigger.go:955` from the reason returned at `:905-907`. The relay/consumer never reaches `:984-999`; the outbox row stays unprocessed and no workflow starts.

**Reproduces on:** dev venue, cut HEAD `cbe53e30ecd5311df1c467cfb95d5bceadcbea2b` (code pins `live_session_trigger.go:893-917,932-959` verified at cut). No service was started by this cut; the log line is the user-reported live observation recorded in `docs/sessions/2026-11-27.md`.

**The fix** — planned by `backend-dev`: at `apps/core/internal/server/live_session_trigger.go:893` add a final `production bool` parameter to `liveSessionBootReason`; keep the nil-DB (`:894-896`) and empty-NATS (`:897-899`) checks outside the new gate; wrap the venue-measurement block (`:900-915`) in `if production`; at the call site (`:959`) pass the `production` value already computed at `:934`. Production behavior is byte-equivalent. This touches an RLS/tenant-isolation decision, so the **full** QA-stage code review applies (`A` floor, team lead, `## Audit`, `L8`) regardless of the final `git diff --numstat` line count. A fix that only silences the warn while leaving the dev venue unmeasured-and-refused elsewhere is a symptom patch and fails `F`.

## Implementation details

- **Exact signature pin.** Change `liveSessionBootReason` at `apps/core/internal/server/live_session_trigger.go:893` to:
  `func liveSessionBootReason(ctx context.Context, publicDB *bun.DB, natsURL string, check func(context.Context, db.RLSVenueQuerier) (db.RLSVenue, error), production bool) string` — `production` is the final argument; no config struct, env lookup or new type is added to this function.
- **Universal guards first.** `if publicDB == nil { return "no database handle" }` (`:894-896`) and `if strings.TrimSpace(natsURL) == "" { return "no NATS URL configured" }` (`:897-899`) execute before the production gate in both modes. No venue checker is called when either guard fires.
- **Production-only venue block.** The default assignment `if check == nil { check = db.CheckRLSVenue }` (`:900-902`), the `check(ctx, publicDB)` call (`:903`), the `ErrRLSVenueUnqualified` / unmeasurable mappings (`:904-909`) and the `Superuser` / `BypassRLS` verdicts (`:910-915`) run **only** when `production == true`. When `production == false`, the function returns `""` after the universal guards. Reason strings, their class-only vocabulary (no role name, id or token in a reason) and the `db.CheckRLSVenue` implementation are unchanged.
- **Call site pin.** `startLiveSessionTrigger` already computes `production := cfg != nil && isProductionEnvironment(cfg.Env)` at `:934`. At `:959` call `liveSessionBootReason(ctx, publicDB, natsURL, deps.rlsCheck, production)` — one argument added, no recomputation of `production`, no second env lookup.
- **Fatal vs. warn paths unchanged.** The `refuse` closure at `:949-957` stays as landed: `production` calls `liveSessionFatal(deps, "server: live.session boot refused", fields...)` at `:952` and returns the no-op stop; non-prod logs `log.Warn("server: live.session relay/consumer skipped", fields...)` at `:955` and returns the no-op stop. With an empty reason in non-prod, execution continues through NATS dial, JetStream ensure and `deps.runRelay` / `deps.runConsumer` at `:984-999`.
- **Existing direct callers.** `apps/core/internal/server/live_session_trigger_test.go:443,449,455` pass the new final argument; the superuser and BYPASSRLS assertions there pass `true` (production), and the qualified-venue assertion may pass either mode. `TestLiveSessionTriggerProductionBootFailClosed` (`:374`) and `TestLiveSessionTriggerRejectsBypassRLS` (`:440`) keep their production fatals and their no-consumer-start assertions.
- **Hermetic named fixtures.** AC1–AC6 use fakes already present in `live_session_trigger_test.go`: a checker closure returning `db.RLSVenue{Superuser: true, BypassRLS: true}`, `new(bun.DB)` as a non-nil handle, `fakeLiveSessionNATS`, and `liveSessionTriggerDeps` with `fatal`, `jsFactory`, `ensureStream`, `runRelay`, `runConsumer` counters/channels. No real Postgres, NATS, JetStream, Temporal, DSN or env change is involved. The optional full-chain proof (drain a real outbox row into a workflow start) is **not** required by this ticket; the focused `deps.runRelay`/`deps.runConsumer` proof is authoritative.
- **No-runtime-isolation-change boundary.** This is boot posture only: no change to `db/rls.go`, tenant context resolution, `SET LOCAL search_path` order, `app.current_tenant`, `current_schema()` verification, F3 deny-on-mismatch, outbox models/writes, job creation, workflow IDs, or `provider_activated.go`. No new env var, config field, opt-in flag, reason string or log message.
- **Rejected outright:** deleting `db.CheckRLSVenue`; adding a dev opt-in env name; making production warn-and-skip; changing ProviderActivation to match; weakening any runtime tenant-scoped write guard.

## Prerequisites

1. **ADR-052 by-addition disclosure (hard prerequisite, owner: `architect`).** Before any implementation commit of this ticket lands, `architect` must append a decision-log row to [`docs/adr/ADR-052-live-session-ownership.md`](../adr/ADR-052-live-session-ownership.md) disclosing that the user ruling of 2026-11-27 knowingly relaxes D9's **non-prod** posture only: the live-session relay/consumer may boot on an unqualified (superuser/BYPASSRLS) dev venue; the D9 production boot assertion remains intact. The ADR file is architect-owned and is **not edited in this ticket's implementation slice**. Stop line: if that disclosure is absent, `backend-dev` records the missing prerequisite in this ticket and stops — no implementation commit, no venue improvisation, no fallback edit of the ADR by another lane.
2. **TKT-207ab decision-log note (owed at close, owner: `backend-lead`).** At close, the closer appends one by-addition note to [TKT-207ab](TKT-207ab-live-session-trigger-consumer.md)'s decision log recording the dev boot-posture change. That is not authorization to edit a `done` ticket in this cut or implementation slice.
3. **No live infrastructure is required.** Every AC runs hermetically against fakes in `apps/core/internal/server`. Stop line: if a named test cannot be driven without a real DB, NATS, JetStream or Temporal, record the missing seam and stop; never point a probe at a shared cluster or improvise a venue.

## Plan

1. `architect` appends the ADR-052 D9 non-prod disclosure (prerequisite above); `backend-dev` then changes the signature, production gate and call site in `live_session_trigger.go`, adds the six named hermetic tests (and updates the three direct callers) in `live_session_trigger_test.go`, runs the scoped suite and static gate, commits its slice under `Refs: TKT-408`, and records the owed TKT-207ab note for the closer. `security` reviews the RLS/dev-posture boundary and records its verdict by addition in `## Audit`; that handoff is not a second implementation lane and does not gate the implementer's commit.
2. `backend-testing` runs the scoped suite with coverage (`cd apps/core && go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and `backend-qa` runs static analysis (`cd apps/core && go vet ./...` plus the touched-package hygiene instruments); all six named AC bars are executed verbatim with their positive guards.
3. QA gate (owner: testing + QA agents + team lead): with the suite green and static clean, have `backend-lead` perform the QA-stage code review — seven criteria, `A` floor, grade plus per-criterion findings recorded in `## Audit`. The full review is mandatory here: the change touches an RLS/tenant-isolation decision, so the narrow bugfix path does not apply. `devops-qa` then runs the read-only `node scripts/gate-doc-integrity.mjs` as the FINAL gate.
4. Lead close-out (owner: `backend-lead`): verify 100% ACs ticked with pasted evidence, all commits landed under `Refs: TKT-408`, QA and the `A`/`A+` code-review row cited from `## Audit`; append the owed TKT-207ab decision-log note, record the close verdict and full commit SHAs in `## Audit`, and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut as a standalone `patch`, P2, `draft`, with one lane and six hermetic AC bars. | The defect is a dev-only boot-posture asymmetry between two sibling relay/consumers; no production caller is wrong, no data is lost in production, and no schema or new feature is involved. P2 places it among data-integrity risks in landed code: the dev outbox row stays unprocessed. | `bugfix` type (the house bugfix fast path invites a ≤5-line review exemption, which is wrong for an RLS decision); P0/P1 (no live production exposure); a family with children (one function, one call site, one test file). |
| 2026-11-27 | Record the user's verbatim ruling — "why not just allow it in dev" and "the ProviderActivation consumer is working so why this one would not" — and adopt the dev-relaxes/prod-fails-closed split. | `provider_activated.go:91-118` starts in dev without a venue check; `live_session_trigger.go:893-917` refuses the same dev role. The user knowingly accepts the bootstrap role in dev, so the smallest correct fix makes the new lane match the working sibling without touching production's assertion. | Make both lanes strict (would still strand the dev outbox row and contradicts the user); make both lanes lax (would delete D9's production assertion); change the dev DSN role (ops scope, no code fix, and ProviderActivation would still be asymmetric). |
| 2026-11-27 | Pin a `production bool` final parameter on `liveSessionBootReason` and pass the value already computed at `startLiveSessionTrigger:934`. | The discriminator already exists at the call site via `isProductionEnvironment`; passing it explicitly keeps the reason function free of config/env lookups and makes the two hermetic ACs (R1/R2) a pure function of one boolean plus the fake checker. | Read the env inside the reason function (couples a pure verdict to config and loses the single-boolean test seam); add an env opt-in name (new name, config drift, and a silent production footgun); a package-global flag (shared mutable state, concurrency hazard). |
| 2026-11-27 | Gate **only** the venue-measurement block (`:900-915`); keep nil-DB and empty-NATS checks before it in both modes. | R3 is a universal guard: an absent handle or URL must refuse in every venue, and the user's ruling is about the RLS role check only. This preserves the fail-closed behavior for genuinely missing dependencies while relaxing only the bootstrap-role verdict. | Skip the whole reason function in dev (would lose universal guards and let a misconfigured dev venue start with no DB/NATS); delete `db.CheckRLSVenue` (destroys production's D9 assertion); weaken the runtime tenant guards (unrelated isolation risk). |
| 2026-11-27 | Keep the production fatal path byte-identical and reject prod warn-and-skip. | ADR-052 D9 requires production to refuse a superuser/BYPASSRLS role and to refuse boot without NATS/JetStream. The user's ruling is explicitly dev-only; a production warn would turn a fail-closed assertion into a silent lifecycle outage. | Production warn-and-skip (D9 violation, silent fail-open for lifecycle work); a shared `production` branch that only changes logging (does not fix dev); changing `liveSessionFatal` (unrelated TKT-207ab seam). |
| 2026-11-27 | Owe the ADR-052 D9 by-addition disclosure to `architect` and pin implementation after it; owe the TKT-207ab decision note to the closer at close. | ADR-052 is architect-owned and `accepted`; this ticket knowingly relaxes one dev posture clause, and ADR records are append-only. Editing it from the implementer slice would break ownership and currency; editing a `done` TKT-207ab record at cut would rewrite closed evidence. | Edit ADR-052 in this slice (architect-owned, append-only, would leave review verdicts stale); land code before the disclosure (an accepted ADR would temporarily contradict shipped behavior); edit TKT-207ab now (done ticket, append-only). |
| 2026-11-27 | Full QA-stage code review regardless of line count. | The change decides whether an RLS venue qualification verdict gates a tenant-data consumer; house rules escalate any fix touching tenant isolation/RLS to the full `A`-floor review even at one line, and this change also updates a signature and tests. | Narrow ≤5-line path (inapplicable to an RLS decision); skipping review on a docs-only-looking ticket (wrong: production code and tests change). |

## Acceptance criteria

Each bar is a single-outcome hermetic `go test` command in `apps/core/internal/server` with a positive guard: exit 0 requires both a successful test run and the exact `--- PASS: <test>` line, so an absent, renamed or skipped fixture cannot pass.

- [ ] **AC1 — Non-prod accepts an unqualified venue (R1).** Named test `TestLiveSessionBootReasonDevAllowsUnqualifiedVenue` in `apps/core/internal/server/live_session_trigger_test.go`: calls `liveSessionBootReason` with `production=false`, a non-nil `new(bun.DB)`, a non-blank NATS URL and a fake checker returning `db.RLSVenue{Superuser: true, BypassRLS: true}`, and asserts the returned reason is `""`. Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionBootReasonDevAllowsUnqualifiedVenue$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionBootReasonDevAllowsUnqualifiedVenue'
SH
```

  → exit 0 (named test passed; a missing or renamed test yields no `--- PASS` line and fails).

- [ ] **AC2 — Production still refuses the same venue (R2).** Named test `TestLiveSessionBootReasonProdRefusesUnqualifiedVenue` in the same file: identical fake and inputs as AC1 with `production=true`, asserting a non-empty refusal reason. Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionBootReasonProdRefusesUnqualifiedVenue$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionBootReasonProdRefusesUnqualifiedVenue'
SH
```

  → exit 0 (named test passed).

- [ ] **AC3 — Nil DB refuses in both modes (R3).** Named test `TestLiveSessionBootReasonNilDBRefusesInBothModes` in the same file: calls the reason function with a nil `*bun.DB` under `production=false` and `production=true`, asserting a non-empty reason in each; no checker invocation is required. Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionBootReasonNilDBRefusesInBothModes$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionBootReasonNilDBRefusesInBothModes'
SH
```

  → exit 0 (named test passed).

- [ ] **AC4 — Empty NATS URL refuses in both modes (R3).** Named test `TestLiveSessionBootReasonEmptyNATSRefusesInBothModes` in the same file: calls the reason function with a non-nil DB, a blank/whitespace NATS URL and both `production` values, asserting a non-empty reason in each; no checker invocation is required. Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionBootReasonEmptyNATSRefusesInBothModes$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionBootReasonEmptyNATSRefusesInBothModes'
SH
```

  → exit 0 (named test passed).

- [ ] **AC5 — Dev boot reaches relay and consumer on the unqualified venue (R4).** Named test `TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue` in the same file: `cfg.Env` is a non-prod value, `deps.rlsCheck` returns a superuser/BYPASSRLS venue, and injected `jsFactory`/`ensureStream`/`runRelay`/`runConsumer` seams record that execution reaches `deps.runRelay` and `deps.runConsumer` (the start outcome). Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue'
SH
```

  → exit 0 (named test passed). This is the focused hermetic proof in place of a full real-outbox→workflow-chain run.

- [ ] **AC6 — Production boot refuses the unqualified venue (R4).** Named test `TestLiveSessionTriggerProdRefusesUnqualifiedVenue` in the same file: `cfg.Env="prod"`, the same unqualified fake checker, and the `deps.fatal` seam records one fatal refusal while `deps.runRelay`/`deps.runConsumer` are not invoked (the refuse outcome). Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionTriggerProdRefusesUnqualifiedVenue$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionTriggerProdRefusesUnqualifiedVenue'
SH
```

  → exit 0 (named test passed).

No AC is waived; all six boxes are ticked at close only after their bars ran green.

## Verification

Commands run and their evidence (implementer pastes close-run outputs at close):

```
cd apps/core && go test ./... -coverprofile=coverage.out  → owed at close: exit 0, all packages green, coverage recorded
cd apps/core && go tool cover -func=coverage.out         → owed at close: coverage reviewed; internal/ packages >= 60%
cd apps/core && go vet ./...                             → owed at close: exit 0, no findings
cd apps/core && go build ./...                           → owed at close: exit 0
cd apps/core && go test ./internal/server -run '^TestLiveSession(BootReason|Trigger)' -count=1 -v → owed at close: green including AC1–AC6 named cases
node scripts/gate-doc-integrity.mjs --quiet              → owed at close (FINAL gate): REGRESSION=0, VERDICT PASS
```

Cut-time evidence (read-only, no code changed by this cut): HEAD `cbe53e30ecd5311df1c467cfb95d5bceadcbea2b`; `live_session_trigger.go:893` holds the four-argument reason function and `:900-915` the venue block; `:934` computes `production`, `:949-957` holds the fatal/warn closure and `:959` the call site; `provider_activated.go:91-118` has no `CheckRLSVenue`; `availability_wiring.go:151-157` pins `prod`/`production`/`staging` as production; `live_session_trigger_test.go:443,449,455` are the direct reason-function callers to update; `:374` and `:440` hold the production-refusal tests that must stay green. Cut-time gate outputs are recorded in `docs/sessions/2026-11-27.md`.

## Audit (QA result + close-out, binding on new tickets)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | backend-testing | QA gate: `cd apps/core && go test ./... -coverprofile=coverage.out` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | backend-qa | Static gate: `cd apps/core && go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | backend-lead | **Code review (QA stage) — grade A/A+** | <seven criteria with per-criterion findings and executed evidence; A floor> |
| <YYYY-MM-DD> | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | backend-lead | Close verdict + commits: `<full SHA> <subject>` | <ACs 6/6 ticked, QA + doc integrity cited, Status → done> |

Every landing commit for this ticket is listed here with its full SHA and one-line scope note at close; no SHA, no traceability; no traceability, no close.

## Files touched (TKT-408)

| File | Date | Commit |
| ---- | ---- | ------ |
| `apps/core/internal/server/live_session_trigger.go` | pending landing | pending landing |
| `apps/core/internal/server/live_session_trigger_test.go` | pending landing | pending landing |

Rows are filled at landing time with the short SHA from `git log --oneline` and the `Refs: TKT-408` footer; this cut touches only this ticket file, the index row and the session log. The architect's ADR-052 disclosure and the closer's TKT-207ab note are owed in other lanes and are appended to those files by their owners.

## Risks / open questions

- The ADR-052 D9 disclosure is a hard prerequisite: if `architect` has not appended it, implementation must not land. No agent may set or amend an ADR status here.
- The `production` boolean uses the existing `isProductionEnvironment` classifier, so `staging` is treated as production. If the dev venue is ever given `Env=staging`, it will still fail closed — intentional, no new env name.
- A full outbox-row→workflow-start proof on a real venue is deliberately out of scope; AC5's focused seam proof is authoritative. If a later ticket wants the end-to-end proof, it opens its own ticket rather than widening this one.
- The exact production-code line count is unknown at cut; regardless of the count, RLS/tenant isolation forces the full code review.
- Shared-tree hazard: the README index and the session file are owned records; this cut adds one row and one timestamped section by addition only, and must not sweep another lane's uncommitted hunks into its commits.
