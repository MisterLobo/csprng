<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Dev: allow live-session relay/consumer on an unqualified RLS venue (production stays fail-closed)

- **Type:** patch
- **Priority:** P2
- **Tags:** backend, security, devops
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); security (review, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Depends on:** [TKT-207ab](TKT-207ab-live-session-trigger-consumer.md) (relay/consumer, done), [ADR-052](../adr/ADR-052-live-session-ownership.md) D9 "Boot posture and fail-closed when NATS/JetStream is unavailable" (boot posture, `accepted`), [ADR-051](../adr/ADR-051-live-session-workflow.md) D1 (the workflow, not the consumer, writes the first `tenant.sessions` row, `accepted`)
- **Depended on by:** none yet
- **Amendment (2026-11-27, by addition):** User ruling "why not just a flag that enables relaxed venue checks" supersedes the environment-derived dev bypass in this draft. The chosen seam is the explicit opt-in flag `CSPRNG_LIVE_SESSION_RELAXED_VENUE` (new env name, default off/empty; exactly `1` enables relaxed venue checks in non-prod **only**; production refuses boot **fatally** before the flag is read). Every pre-amendment line, AC1–AC6, decision row and section stays byte-identical; AC7–AC10 supplement AC1–AC6 at the close bar. `**Depends on:**` above stands unchanged; `Status` stays `draft` and the roster is unchanged.

## Goal

In non-production venues the live-session relay/consumer boots on the existing dev bootstrap (superuser/BYPASSRLS) database role and drains confirmed-booking outbox rows into `LiveSessionWorkflow` starts, exactly as the ProviderActivation consumer already does. Production keeps the [ADR-052](../adr/ADR-052-live-session-ownership.md) D9 fail-closed boot assertion byte-for-byte: a superuser/BYPASSRLS venue still produces a fatal boot refusal. The change is **boot posture only** — no runtime tenant-isolation guard, RLS checker, env name, outbox, job or workflow byte changes.

## Requirements

- **R1 — Non-prod skips only venue qualification.** With `production=false`, `liveSessionBootReason` returns an empty reason for a superuser or BYPASSRLS venue: the `db.CheckRLSVenue` measurement and its role verdicts are not evaluated. The nil-DB and empty-NATS checks still run first in every venue. Supersedes: ADR-052 D9 (`docs/adr/ADR-052-live-session-ownership.md:75`) non-prod venue posture, via user ruling 2026-11-27 (by-addition architect disclosure owed before implementation; production half of D9 intact).
- **R2 — Production venue refusal is unchanged.** With `production=true`, the same superuser/BYPASSRLS venue yields a non-empty refusal reason, and `startLiveSessionTrigger` still treats any non-empty reason as a fatal boot refusal. Supersedes: none (preserves ADR-052 D9 production posture).
- **R3 — Universal guards stay universal.** A nil database handle and a blank NATS URL each produce a non-empty refusal reason in **both** modes, before any venue measurement. Supersedes: none.
- **R4 — Only the boot decision changes.** `startLiveSessionTrigger` passes its already-computed `production` value into the reason function; in non-prod a clean reason lets execution reach `deps.runRelay` / `deps.runConsumer`, in prod the fatal path still refuses. No runtime tenant-scoped write guard, RLS policy, env name, or ProviderActivation code is altered. Supersedes: none.
- **R5 — Dev opt-in relaxes the venue verdict only when the flag is set (added 2026-11-27, by addition).** With a non-prod venue and `CSPRNG_LIVE_SESSION_RELAXED_VENUE` set to exactly `1`, `liveSessionBootReason` returns an empty reason for a superuser/BYPASSRLS venue and boot reaches `deps.runRelay` / `deps.runConsumer`; unset or any other value is not an opt-in. Supersedes: none (R1's dev outcome is re-cited here at the flag seam; R1 stays byte-identical).
- **R6 — Production stays FATAL when the flag is set (added 2026-11-27, by addition).** With `production=true` and the flag `1`, the reason function returns a non-empty refusal reason (it never skips the venue block) and the unchanged `refuse` closure turns that reason into one `liveSessionFatal` call with no relay/consumer start. Supersedes: none (preserves ADR-052 D9 production posture).
- **R7 — Flag absent keeps the strict venue gate in dev (added 2026-11-27, by addition).** With a non-prod venue and the flag unset or empty, the strict `db.CheckRLSVenue` block applies and a superuser/BYPASSRLS venue yields a non-empty refusal reason. Supersedes: none.
- **R8 — Check order is load-bearing (added 2026-11-27, by addition).** Universal nil-DB and empty-NATS guards run first without consulting env or flag; `production` is computed at the call site and passed in; the flag is read through `config.GetEnv(const, "")`; a non-empty reason is returned BEFORE the unchanged `refuse` closure turns it FATAL; only `!production && flag == "1"` skips the venue-measurement block; every other combination keeps strict `CheckRLSVenue`. Supersedes: none (reconciles cut-time ordering prose by addition).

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
- **By addition (2026-11-27) — scope correction: the flag seam IS this ticket's deliverable.** The cut-time out-of-scope and rejected-outright bullets above at `:52` (new environment names and opt-in flags), `:86` (no new env var, config field or opt-in flag) and `:87` ("adding a dev opt-in env name") are LANDED HISTORY, stay byte-identical, and are SUPERSEDED by the user's explicit 2026-11-27 flag ruling and by the decision row below. This ticket explicitly AUTHORIZES the new environment name `CSPRNG_LIVE_SESSION_RELAXED_VENUE` and one new exported config constant in `apps/core/internal/config/config.go` (a name only, never a value, no config struct field), read solely through `config.GetEnv(const, "")`; the flag-driven reason and the new named hermetic tests are in scope with it. Nothing else in `## Scope` changes: no runtime tenant-isolation guard, no `db.CheckRLSVenue` edit, no ProviderActivation change, no ADR edit, no venue or service is in scope.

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
- **Amendment note — explicit flag seam, prod-fatal refusal and pinned check order (2026-11-27, by addition).** Supersedes the environment-derived `production bool` in the bullets above; those bullets stay as the cut record and are not edited. The seam is the explicit opt-in flag `CSPRNG_LIVE_SESSION_RELAXED_VENUE`, a **new** env name deliberately authorized by this ticket (declared as a new exported constant in `apps/core/internal/config/config.go` alongside the existing `DevStripeSecretKeyEnv` / `DevStripePublishableKeyEnv` / `TemporalNamespaceEnv` constants — a name only, never a value), read only through `config.GetEnv("CSPRNG_LIVE_SESSION_RELAXED_VENUE", "")` (`apps/core/internal/config/config.go:154`). Default off/empty; only the exact value `1` unlocks relaxed venue checks. Pinned order in `liveSessionBootReason` (`apps/core/internal/server/live_session_trigger.go:893`, called from the call site at `:959`): (a) `isProductionEnvironment(cfg.Env)` is evaluated **first**; when the venue is production AND the flag is `1`, the process refuses boot **fatally** via the existing `liveSessionFatal` path at `:949-954` — the production refusal wins before the flag is read, mirroring the `errStripeWiringProdEnvRefused` style (`apps/core/internal/server/stripe_wiring.go:57-60,145-153`); this is a fatal refusal, **never** a warn-and-skip and never a silent ignore, so a prod venue cannot silently relax; (b) only after the prod check passes, read the flag via `config.GetEnv("CSPRNG_LIVE_SESSION_RELAXED_VENUE", "")` (new exported constant in `config.go` alongside the existing ones, never a value); (c) if the flag is not `1`, keep the `db.CheckRLSVenue` block byte-identical (the current strict gate); if the flag is `1` in a non-prod venue, skip **only** the venue measurement (the `db.CheckRLSVenue` call and its superuser/BYPASSRLS verdicts), leaving the reason empty so execution continues; (d) the nil-DB and empty-NATS checks remain universal and first in every venue, including when the flag is `1`. The `production` value already computed at `:934` still drives the fatal-vs-warn closure at `:949-957`; the flag gates only the venue-measurement block, never the universal guards or the fatal production path. Runtime tenant-isolation checks are unchanged — no change to `SET LOCAL search_path`, `app.current_tenant`, `current_schema()` verification, F3 deny-on-mismatch, outbox/job/workflow bytes, and no change to `ProviderActivation`. The earlier ADR-052 pin is satisfied by the opt-in being explicit and prod-fatal; no existing env name is reused or renamed, and no reason string or log message is added.
- **Authoritative check-order paragraph (2026-11-27, by addition; supersedes the ordering prose above, which stays byte-identical).** Pinned execution order in `liveSessionBootReason` (`apps/core/internal/server/live_session_trigger.go:893`), called from `startLiveSessionTrigger` at `:959`: (a) the universal `publicDB == nil` and `strings.TrimSpace(natsURL) == ""` guards run FIRST in every venue and do not consult `cfg.Env` or the flag; (b) `production` is computed at the call site (`live_session_trigger.go:934`) and passed into the reason function, never recomputed inside it; (c) the flag is read ONLY through `config.GetEnv(CSPRNG_LIVE_SESSION_RELAXED_VENUE, "")` with the new exported config constant (a name, never a value), default empty; (d) if `production && flag == "1"`, the reason function returns a non-empty refusal reason and the UNCHANGED `refuse` closure at `:949-957` turns that reason FATAL through `liveSessionFatal` at `:952` — the fatal happens on the returned reason, NOT "before the flag is read"; that earlier wording is explicitly REJECTED as self-contradictory with the flag-seam decision and AC8/AC10; (e) if `!production && flag == "1"`, skip ONLY the venue-measurement block `:900-915` so the reason stays empty and boot continues; (f) otherwise, with the flag absent or not `1` in either mode, keep the strict `db.CheckRLSVenue` block unchanged. The prod-wins ordering is barred by AC13's named reason-return test and AC10's unchanged fatal test; AC11 bars the dev flag-on half and AC14 the flag-absent half. No ordering claim rests on prose alone.

## Prerequisites

1. **ADR-052 by-addition disclosure (hard prerequisite, owner: `architect`).** Before any implementation commit of this ticket lands, `architect` must append a decision-log row to [`docs/adr/ADR-052-live-session-ownership.md`](../adr/ADR-052-live-session-ownership.md) disclosing that the user ruling of 2026-11-27 knowingly relaxes D9's **non-prod** posture only: the live-session relay/consumer may boot on an unqualified (superuser/BYPASSRLS) dev venue; the D9 production boot assertion remains intact. The ADR file is architect-owned and is **not edited in this ticket's implementation slice**. Stop line: if that disclosure is absent, `backend-dev` records the missing prerequisite in this ticket and stops — no implementation commit, no venue improvisation, no fallback edit of the ADR by another lane.
2. **TKT-207ab decision-log note (owed at close, owner: `backend-lead`).** At close, the closer appends one by-addition note to [TKT-207ab](TKT-207ab-live-session-trigger-consumer.md)'s decision log recording the dev boot-posture change. That is not authorization to edit a `done` ticket in this cut or implementation slice.
3. **No live infrastructure is required.** Every AC runs hermetically against fakes in `apps/core/internal/server`. Stop line: if a named test cannot be driven without a real DB, NATS, JetStream or Temporal, record the missing seam and stop; never point a probe at a shared cluster or improvise a venue.
4. **By addition (2026-11-27) — the ADR-052 prerequisite is LANDED, not pending and not re-opened.** Item 1 above is landed history: `architect` appended the by-addition D9 dev-posture disclosure to ADR-052 at commit `0842e2374f901f37450e63864d94ff1794384929` (a Consequences note and one decision-log row), and the ADR file is byte-unchanged by this fix set. That landed disclosure describes the SUPERSEDED environment-derived `production bool` design and explicitly says "no new env name or opt-in flag"; the user's later flag ruling makes this ticket's decision log the authoritative posture record. No further ADR disclosure is owed, required or permitted by this fix set, and implementation is NOT blocked on any ADR edit. Items 2 and 3 stand as cut: the TKT-207ab note is owed at close, and every AC remains hermetic.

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
| 2026-11-27 | Superseding seam: explicit opt-in flag `CSPRNG_LIVE_SESSION_RELAXED_VENUE` (new env name, default off/empty). Exactly `1` enables relaxed venue checks in a non-prod venue; unset or anything else keeps the strict `db.CheckRLSVenue` gate. Nil-DB and empty-NATS checks stay universal; runtime tenant-isolation checks are unchanged. **Prod is fail-closed and FATAL, not warn-and-skip:** when `isProductionEnvironment(cfg.Env)` is true AND the flag is `1`, the process refuses boot through the existing `liveSessionFatal` path (`apps/core/internal/server/live_session_trigger.go:949-954`) — the production refusal wins before the flag is read, so a prod venue can never silently relax or merely warn. Mirror the guard-class style of `errStripeWiringProdEnvRefused` (`apps/core/internal/server/stripe_wiring.go:57-60,145-153`). | User ruling 2026-11-27 "why not just a flag that enables relaxed venue checks" replaces the environment-derived bypass. An explicit flag is auditable and deliberate: relaxation happens only when an operator sets a dedicated name, never because `ENV` was mislabeled as dev. The prod refusal is FATAL via `liveSessionFatal`, not a warned reason, because a dangerous setting in prod must stop the process — warn-and-skip would silently ignore it, and ignoring the flag in prod would fail open to misconfiguration. The name is new and deliberately authorized by this ticket, so the earlier ADR-052 pin is satisfied by the opt-in being explicit and prod-refused, not by reusing any existing env name. | Environment-derived bypass (original ticket design — a mislabeled `ENV` could silently relax a prod venue); **warn-and-skip the flag in prod** (rejected: silently ignores a dangerous setting); **ignore the flag in prod** (rejected: fails open to misconfiguration); removing `db.CheckRLSVenue` (destroys the production D9 assertion); a new env that prod may enable (violates fail-closed); changing `startProviderActivated` / `provider_activated.go` (out of scope, unrelated lane). |
| 2026-11-27 | This amendment supersedes the environment-derived design **by addition only**: every pre-amendment line, AC1–AC6, decision row and section stays byte-identical; the flag seam, implementation-order note, AC7–AC10 and verification notes are appended. Status stays `draft` and the roster stays unchanged. | The record is append-only (house rules): a superseding ruling is written as new dated rows and new bars, never by rewriting the cut. Preserving AC1–AC6 byte-for-byte keeps the already-pinned bars and their evidence intact while AC7–AC10 supplement them at the close bar; no acceptance criterion is weakened or removed. | Rewrite AC1–AC6 in place (would break byte-identity and the append-only rule); close or promote the draft (not authorized — PM cutter only, no pre-flight/dispatch); edit ADR-052 or any code (architect-owned and implementer-owned respectively); warn-and-skip in prod (rejected above — fails the fail-closed requirement). |
| 2026-11-27 | PASS-1 fix (technical C+ and lifecycle C+ HOLDs): AC1 and AC5 are LANDED HISTORY, byte-identical and SUPERSEDED at close by NEW AC11 and AC12. | AC1's dev reason bar and AC5's dev relay/consumer bar describe the environment-derived `production bool` outcome without the flag, so AC9's flag-absent strict outcome makes an unconditional dev-relax reading contradictory. AC11 (`TestLiveSessionBootReasonRelaxedVenueFlagInDevStartAllowed`) and AC12 (`TestLiveSessionTriggerRelaxedFlagInDevStartsRelayConsumer`) pin the dev-relax outcome to the flag set to exactly `1`, each with a single-outcome positive `--- PASS:` guard. TKT-155g precedent: a superseded bar stays byte-identical and its box is ticked at close only on its cited replacement's green evidence. No waiver is created and no waivers section is added. | Rewrite AC1/AC5 in place (breaks append-only and destroys landed evidence); waive them (the house rule requires 100% ticked ACs and no waivers section exists); promote with contradictory bars (a strict-flag build could pass AC1/AC5 yet fail AC9). |
| 2026-11-27 | Scope correction by addition: AUTHORIZE the new env name `CSPRNG_LIVE_SESSION_RELAXED_VENUE` and one new exported config constant; the cut-time out-of-scope and rejected-outright bullets at `:52`, `:86` and `:87` are LANDED HISTORY and SUPERSEDED. | The user's explicit 2026-11-27 flag ruling ("why not just a flag that enables relaxed venue checks") makes the opt-in seam the ticket's deliverable; a strict reading of the cut bullets would make AC7–AC14 unsatisfiable. Only the name is new: no value, no config field and no env lookup outside `config.GetEnv(const, "")`; the rest of `## Scope` stands. | Keep the cut bullets authoritative (contradicts the user's ruling and the new bars); edit the bullets in place (append-only violation); add a config field or hardcode the value (scope creep and a silent production footgun). |
| 2026-11-27 | ADR posture recorded ONLY in this ticket: ADR-052 is untouched and this decision log is the authoritative posture record; the landed disclosure at `0842e237` is LANDED HISTORY describing the superseded environment-derived `production bool` design. | The landed ADR-052 D9 disclosure explicitly says "no new env name or opt-in flag" and names a `production bool` carrier; the user's flag ruling supersedes that design. The user ruled "do not amend the ADR only record the posture in the ticket", so no new ADR disclosure is required or permitted. Any earlier "ADR disclosure owed" or "ADR pin satisfied" language in this ticket is SUPERSEDED by this row; the ADR file stays byte-identical and implementation is not blocked on an ADR edit. | Amend ADR-052 again or add a new ADR disclosure (user ruling forbids it and the ADR is architect-owned and append-only); treat the landed disclosure as authoritative for the flag design (it describes a superseded seam); keep implementation gated on an ADR edit (no such edit is owed). |
| 2026-11-27 | Authoritative check order by addition: universal guards first, `production` computed at the call site, flag read through `config.GetEnv`, a non-empty reason returned and then turned FATAL by the unchanged `refuse` closure; the "fatal before the flag is read" wording is REJECTED. | The amendment prose at `:88` and the decision row at `:117` ordered the production refusal ahead of the flag read, which contradicts AC8 (a reason is returned) and the unchanged `:949-957` closure (which fires on the returned reason). The reason function returns a reason; it does not call `liveSessionFatal`. AC13 bars the reason-return and prod-wins half, AC10 bars the fatal invocation, AC11 bars the dev flag-on half and AC14 the flag-absent half. | Fatal inside the reason function before reading the flag (contradicts the unchanged closure and AC8); read the flag before the universal guards (breaks R3); recompute `production` inside the reason function (loses the single-boolean seam). |
| 2026-11-27 | AC citations and close dispositions by addition: R5–R8 are cited on AC11–AC14; AC7–AC10 stay byte-identical, with AC7, AC8 and AC9 ticked at close on cited replacement evidence and AC10 ticked on its own bar. | The technical lane found uncited ACs; new R-cited bars carry the flag seam without rewriting cut text. AC11 is the longer-named replacement for AC7's prefix name and for AC1's dev-reason outcome; AC12 replaces AC5's dev-start outcome; AC13 replaces AC8's reason-return half; AC14 replaces AC9 with a distinct longer needle. AC10 already covers the fatal invocation and stays operative. All originals remain unticked in this draft and none is waived. | Insert `(R5)`–`(R8)` into AC1–AC10 in place (append-only violation); leave uncited bars as the only carriers (fails the citation bar); reuse an identical needle for AC9 and AC14 (ambiguous guard). |
| 2026-11-27 | Count reconciliation by addition: the authoritative close set is AC1–AC14; every "six named cases", "six bars", "6/6" and "ten boxes" line above is LANDED HISTORY. | The cut, amendment and fix sets each recorded their own count at their own time; none is rewritten. The close lane ticks all 14 boxes: AC1–AC6 on their own guarded bars, AC7 on AC11 evidence, AC8 on AC13 evidence, AC9 on AC14 evidence, AC10 on its own bar, and AC11–AC14 on their own bars, per the TKT-155g precedent. | Rewrite the historical counts in place (append-only violation); treat only the first six bars as operative (drops the flag seam); treat only the new four as operative (drops the landed production and universal-guard bars). |
| 2026-11-27 | PASS-1 fix set landed by addition only (PM cutter: no promotion, dispatch, pre-flight, implementation, QA, close or push): four new named bars AC11–AC14, R5–R8, the Scope, Prerequisites, Risks and Implementation-details amendments, and the ADR-posture record. | Both pass-1 lanes HOLD at technical C+ and lifecycle C+; each blocker was closed by an appended row, note or bar, never by rewriting a cut line, AC box, decision row or section. Landed evidence stays byte-identical while every operative outcome becomes cited, executable and non-contradictory; the ticket stays `draft` with all boxes unticked and dispatch remains the user's explicit ruling. | Edit prior lines in place (breaks append-only and byte-identity); amend the ADR (user ruling forbids it); promote with contradictory bars (would ship an unsatisfiable close gate); ignore the citations (technical HOLD persists). |
| 2026-11-27 | Dual pre-flight ACCEPT and auto-promotion draft → open: technical lane (backend-lead) ACCEPT grade A− (14 bars executable and non-vacuous, implementation-detail A−, no blockers) and lifecycle lane (backend-qa) ACCEPT grade A− (structure, metadata, gates green); 2 of 10 passes — pass-1 HOLD C+ on five propagation blockers, pass-2 dual ACCEPT. Both lanes unprimed at HEAD 3aeddd276bab76662f5f7743c410dc87ede6cf7b. The pass-1 fix, landed by addition, closed every blocker: R5–R8 added and cited, new bars AC11–AC14, scope authorization of the new env name and config constant, ticket-only ADR posture, and the authoritative check order; supersession close set AC1→AC11 / AC5→AC12 / AC7→AC11 / AC8→AC13 / AC9→AC14 with every original byte-identical. Three non-blocking residuals are recorded, not repaired: AC10 uncited on its own line but cited via AC13 and this row; a stale internal pin at :129; and the provenance of two user rulings absent from the session log, with the operative fact verified (no ADR byte edited). To make this ticket the authoritative record, those rulings are recorded verbatim here: "why not just a flag that enables relaxed venue checks" and "do not amend the ADR only record the posture in the ticket". `Status` flips draft → open in this commit as the one-HEAD auto-promotion; ACs stay unticked and dispatch remains the user's explicit ruling; no QA, close, ADR edit or push by this lane. | House rule draft→open auto-promotion fires when both halves ACCEPT at one HEAD; that condition holds at 3aeddd276bab76662f5f7743c410dc87ede6cf7b, so the ticket file, its single README index status cell and this flip record change together in one commit. Both grades are A− with distinct scopes: the technical lane verified 14 executable non-vacuous bars with implementation-detail A− and no blockers, the lifecycle lane verified structure, metadata and green gates; neither is the A-floor code-review grade and neither runs a gate on an unbuilt slice. The residuals are explicitly non-blocking — AC10's citation is carried by AC13 plus this row instead of an in-place edit, the :129 pin is landed history preserved by append-only, and the missing session provenance is cured by recording both rulings verbatim here while the verified operative fact (ADR untouched) stands. Append-only forbids rewriting any prior line, row or AC box, so promotion is by addition only; leaving the draft up would deny the evidenced flip, and dispatching or ticking would pre-empt the user's ruling and the close bars. | Keep Status draft pending a separate dispatch instruction — rejected: house rule auto-promotes on dual ACCEPT at one HEAD and the flip needs no dispatch instruction. Dispatch the implementation lane now — rejected: dispatch stays the user's explicit ruling at that HEAD; this lane is PM cutter only. Tick ACs or run QA and close — rejected: ACs stay unticked until their bars are met at close and no build exists to grade. Amend ADR-052 or add a new ADR disclosure — rejected: the user ruled "do not amend the ADR only record the posture in the ticket" and the ADR is architect-owned and append-only. Rewrite AC1–AC10 or earlier decision rows in place to erase the residuals — rejected: append-only and byte-identity; every supersession is by addition. Edit other README cells or rows — rejected: PM mirrors only the status cell. Push — rejected: commits stay local. |
| 2026-11-27 | AC1–AC10 are SUPERSEDED at close by AC15–AC24 (TKT-155g precedent); the originals stay byte-identical and their boxes stand ticked on the corrected bars' green evidence, never re-run with the broken `tee` form. | The ten original bars pin the `go test … tee /dev/stderr … grep -q` shape under `bash -o pipefail`: `grep -q` closes the pipe at the first match, `tee` takes SIGPIPE (128+13, exit 141), and this harness's redirected fd 2 also makes `/dev/stderr` unopenable. That is a mechanical bar-construction defect, not a test failure: the testing lane proved all 14 substantive ACs green on captured output, and this PM's re-execution of the ten corrected AC15–AC24 bars exited 0 with `OK` and the literal `--- PASS:` needle. Superseding by addition keeps the landed AC text and its evidence intact while making every close bar mechanically executable; byte-identity is the house append-only rule and the TKT-155g precedent governs the tick disposition. | Edit AC1–AC10 in place to the captured-output form (breaks byte-identity and the append-only rule and destroys landed evidence); ignore the 141 exits and close on the original bars (a mechanically red bar cannot be a close bar); close with the broken bars plus a prose waiver (no waivers section exists and 100% ticked ACs must rest on executable green bars); change any test, env name, config constant or production posture (the defect is in the bar, not the implementation, and implementation is out of this PM cutter lane's scope). |

## Acceptance criteria

Each bar is a single-outcome hermetic `go test` command in `apps/core/internal/server` with a positive guard: exit 0 requires both a successful test run and the exact `--- PASS: <test>` line, so an absent, renamed or skipped fixture cannot pass.

- [x] **AC1 — Non-prod accepts an unqualified venue (R1).** Named test `TestLiveSessionBootReasonDevAllowsUnqualifiedVenue` in `apps/core/internal/server/live_session_trigger_test.go`: calls `liveSessionBootReason` with `production=false`, a non-nil `new(bun.DB)`, a non-blank NATS URL and a fake checker returning `db.RLSVenue{Superuser: true, BypassRLS: true}`, and asserts the returned reason is `""`. Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionBootReasonDevAllowsUnqualifiedVenue$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionBootReasonDevAllowsUnqualifiedVenue'
SH
```

  → exit 0 (named test passed; a missing or renamed test yields no `--- PASS` line and fails).

- [x] **AC2 — Production still refuses the same venue (R2).** Named test `TestLiveSessionBootReasonProdRefusesUnqualifiedVenue` in the same file: identical fake and inputs as AC1 with `production=true`, asserting a non-empty refusal reason. Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionBootReasonProdRefusesUnqualifiedVenue$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionBootReasonProdRefusesUnqualifiedVenue'
SH
```

  → exit 0 (named test passed).

- [x] **AC3 — Nil DB refuses in both modes (R3).** Named test `TestLiveSessionBootReasonNilDBRefusesInBothModes` in the same file: calls the reason function with a nil `*bun.DB` under `production=false` and `production=true`, asserting a non-empty reason in each; no checker invocation is required. Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionBootReasonNilDBRefusesInBothModes$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionBootReasonNilDBRefusesInBothModes'
SH
```

  → exit 0 (named test passed).

- [x] **AC4 — Empty NATS URL refuses in both modes (R3).** Named test `TestLiveSessionBootReasonEmptyNATSRefusesInBothModes` in the same file: calls the reason function with a non-nil DB, a blank/whitespace NATS URL and both `production` values, asserting a non-empty reason in each; no checker invocation is required. Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionBootReasonEmptyNATSRefusesInBothModes$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionBootReasonEmptyNATSRefusesInBothModes'
SH
```

  → exit 0 (named test passed).

- [x] **AC5 — Dev boot reaches relay and consumer on the unqualified venue (R4).** Named test `TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue` in the same file: `cfg.Env` is a non-prod value, `deps.rlsCheck` returns a superuser/BYPASSRLS venue, and injected `jsFactory`/`ensureStream`/`runRelay`/`runConsumer` seams record that execution reaches `deps.runRelay` and `deps.runConsumer` (the start outcome). Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue'
SH
```

  → exit 0 (named test passed). This is the focused hermetic proof in place of a full real-outbox→workflow-chain run.

- [x] **AC6 — Production boot refuses the unqualified venue (R4).** Named test `TestLiveSessionTriggerProdRefusesUnqualifiedVenue` in the same file: `cfg.Env="prod"`, the same unqualified fake checker, and the `deps.fatal` seam records one fatal refusal while `deps.runRelay`/`deps.runConsumer` are not invoked (the refuse outcome). Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionTriggerProdRefusesUnqualifiedVenue$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionTriggerProdRefusesUnqualifiedVenue'
SH
```

  → exit 0 (named test passed).

No AC is waived; all six boxes are ticked at close only after their bars ran green.

- [x] **AC7 — Relaxed-venue flag allows the unqualified venue in dev (added 2026-11-27).** Named test `TestLiveSessionBootReasonRelaxedVenueFlagInDev` in `apps/core/internal/server/live_session_trigger_test.go`: non-prod `cfg.Env`, the flag set to exactly `1` via `t.Setenv` using the new exported config constant for `CSPRNG_LIVE_SESSION_RELAXED_VENUE`, a non-nil `new(bun.DB)`, a non-blank NATS URL and a fake checker returning `db.RLSVenue{Superuser: true, BypassRLS: true}`; assert the returned reason is `""` (start allowed). Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionBootReasonRelaxedVenueFlagInDev$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionBootReasonRelaxedVenueFlagInDev'
SH
```

  → exit 0 (named test passed; a missing or renamed test yields no `--- PASS` line and fails).

- [x] **AC8 — Prod + flag=1 returns a non-empty refusal reason (added 2026-11-27).** Named test `TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd` in the same file: production `cfg.Env` (`prod`), the flag set to `1`, the same unqualified fake venue and inputs; assert the returned reason is non-empty (fail-closed). Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd'
SH
```

  → exit 0 (named test passed).

- [x] **AC9 — Flag absent keeps the strict venue gate in dev (added 2026-11-27).** Named test `TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue` in the same file: non-prod `cfg.Env`, the flag unset (empty default), non-nil DB, non-blank NATS and the same unqualified fake checker; assert the returned reason is non-empty (the strict `db.CheckRLSVenue` gate still applies). Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue'
SH
```

  → exit 0 (named test passed).

- [x] **AC10 — Prod + flag=1 takes the FATAL refuse path, not warn-and-skip (added 2026-11-27).** Named test `TestLiveSessionTriggerRelaxedFlagProdRefusesBoot` in the same file: `cfg.Env="prod"`, the flag set to exactly `1` via `t.Setenv` using the new exported config constant for `CSPRNG_LIVE_SESSION_RELAXED_VENUE`, the unqualified fake checker, and an injected `deps.fatal` fake hook; assert the fake fatal hook records one fatal refusal with the production refusal reason (not a warn), and that `deps.runRelay` / `deps.runConsumer` are not invoked. Pass bar:

```
cd apps/core && bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionTriggerRelaxedFlagProdRefusesBoot$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionTriggerRelaxedFlagProdRefusesBoot'
SH
```

  → exit 0 (named test passed). This is the explicit fail-closed/fatal proof: the flag cannot be warn-and-skipped or silently ignored in prod.

AC7–AC10 supplement AC1–AC6 and are additional close bars; AC1–AC6 stay byte-identical and none of the ten boxes is waived — all ten are ticked at close only after their bars ran green.
- [x] **AC11 — Dev flag-on reason allows the unqualified venue, R5/R8-cited (new PASS-1 bar; supersedes AC1 and AC7 at close; both stay byte-identical). (R5) (R8)** Named test `TestLiveSessionBootReasonRelaxedVenueFlagInDevStartAllowed` in `apps/core/internal/server/live_session_trigger_test.go`: non-prod `cfg.Env`, `t.Setenv` of the new exported config constant for `CSPRNG_LIVE_SESSION_RELAXED_VENUE` set to exactly `1`, non-nil `new(bun.DB)`, non-blank NATS URL and a fake checker returning `db.RLSVenue{Superuser: true, BypassRLS: true}`; assert the returned reason is `""` (start allowed). Pass bar (single outcome, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionBootReasonRelaxedVenueFlagInDevStartAllowed$' -count=1 -v 2>&1) && printf '%s\n' "$out" && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionBootReasonRelaxedVenueFlagInDevStartAllowed' && echo OK
```

  → exit 0 with output `OK` and the exact `--- PASS:` line; a missing, renamed or skipped fixture yields no `--- PASS:` line and exits 1. The longer name deliberately supersedes AC7's prefix name and AC1's flag-blind dev-reason outcome.

- [x] **AC12 — Dev flag-on boot reaches relay and consumer, R5/R8-cited (new PASS-1 bar; supersedes AC5 at close; AC5 stays byte-identical). (R5) (R8)** Named test `TestLiveSessionTriggerRelaxedFlagInDevStartsRelayConsumer` in the same file: non-prod `cfg.Env`, flag set to exactly `1` via `t.Setenv` with the new exported constant, unqualified fake checker, and injected `jsFactory`/`ensureStream`/`runRelay`/`runConsumer`/`fatal` seams; assert both `runRelay` and `runConsumer` are invoked once and `fatal` is not invoked (the start outcome). Pass bar (single outcome, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionTriggerRelaxedFlagInDevStartsRelayConsumer$' -count=1 -v 2>&1) && printf '%s\n' "$out" && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionTriggerRelaxedFlagInDevStartsRelayConsumer' && echo OK
```

  → exit 0 with output `OK` and the exact `--- PASS:` line; a missing or renamed fixture fails the guard.

- [x] **AC13 — Prod + flag=1 returns a non-empty refusal reason before any venue skip, R6/R8-cited (new PASS-1 bar; supersedes AC8 at close; AC8 stays byte-identical). (R6) (R8)** Named test `TestLiveSessionBootReasonProdFlagOneReasonRefused` in the same file: `cfg.Env="prod"`, flag set to `1` via `t.Setenv` with the new exported constant, the same unqualified fake venue, non-nil DB and non-blank NATS; assert the returned reason is non-empty (prod wins: the flag cannot relax or skip the venue block) and that this function itself does not invoke any fatal hook — the unchanged `refuse` closure is what turns the returned reason FATAL. Pass bar (single outcome, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionBootReasonProdFlagOneReasonRefused$' -count=1 -v 2>&1) && printf '%s\n' "$out" && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionBootReasonProdFlagOneReasonRefused' && echo OK
```

  → exit 0 with output `OK` and the exact `--- PASS:` line; a missing or renamed fixture fails the guard. This is the reason-return half of AC10's fatal invocation.

- [x] **AC14 — Flag absent keeps the strict venue gate in dev, R7-cited (new PASS-1 bar; supersedes AC9 at close; AC9 stays byte-identical; distinct longer needle). (R7)** Named test `TestLiveSessionBootReasonFlagAbsentKeepsStrictVenueCited` in the same file: non-prod `cfg.Env`, the flag unset or empty (no `t.Setenv`), non-nil DB, non-blank NATS and the same unqualified fake checker; assert the returned reason is non-empty because strict `db.CheckRLSVenue` still applies. Pass bar (single outcome, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionBootReasonFlagAbsentKeepsStrictVenueCited$' -count=1 -v 2>&1) && printf '%s\n' "$out" && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionBootReasonFlagAbsentKeepsStrictVenueCited' && echo OK
```

  → exit 0 with output `OK` and the exact `--- PASS:` line; a missing or renamed fixture fails the guard.

**By addition (2026-11-27) — close dispositions for uncited originals.** AC1, AC5, AC7, AC8 and AC9 stay byte-identical and unticked in this draft: AC1 is ticked at close only on AC11's green evidence, AC5 on AC12's, AC7 on AC11's, AC8 on AC13's and AC9 on AC14's (TKT-155g precedent). AC2, AC3, AC4, AC6 and AC10 stay byte-identical and are ticked on their own green bars; AC10's R6/R8 citation is carried by AC13 and the decision log. No box is waived and no waivers section exists.

**By addition (2026-11-27, PM cutter) — corrected single-outcome re-bars AC15–AC24.** Each bar below mirrors one of AC1–AC10 exactly by name, named fixture and intent, in the AC11-style captured-output form, with no pipe to `tee` and no `pipefail` SIGPIPE. Each carries the requirement citation of the original it re-bars (for AC7–AC10, the citation the decision log assigns to their replacement bars AC11/AC13/AC14). AC1–AC10 stay byte-identical and are SUPERSEDED at close by these bars per the decision row above; no test, env name, config constant or production posture is changed by this pass.

- [x] **AC15 — Non-prod accepts an unqualified venue (corrected re-bar of AC1; AC1 stays byte-identical). (R1)** Named test `TestLiveSessionBootReasonDevAllowsUnqualifiedVenue` in `apps/core/internal/server/live_session_trigger_test.go`: calls `liveSessionBootReason` with `production=false`, a non-nil `new(bun.DB)`, a non-blank NATS URL and a fake checker returning `db.RLSVenue{Superuser: true, BypassRLS: true}`, and asserts the returned reason is `""`. Pass bar (single outcome, captured output, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionBootReasonDevAllowsUnqualifiedVenue$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionBootReasonDevAllowsUnqualifiedVenue' && echo OK
```

  → exit 0 with `OK` and the literal `--- PASS: TestLiveSessionBootReasonDevAllowsUnqualifiedVenue` line in captured output; executed green 2026-11-27 (see Verification).

- [x] **AC16 — Production still refuses the same venue (corrected re-bar of AC2; AC2 stays byte-identical). (R2)** Named test `TestLiveSessionBootReasonProdRefusesUnqualifiedVenue` in the same file: identical fake and inputs as AC15 with `production=true`, asserting a non-empty refusal reason. Pass bar (single outcome, captured output, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionBootReasonProdRefusesUnqualifiedVenue$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionBootReasonProdRefusesUnqualifiedVenue' && echo OK
```

  → exit 0 with `OK` and the literal `--- PASS: TestLiveSessionBootReasonProdRefusesUnqualifiedVenue` line in captured output; executed green 2026-11-27 (see Verification).

- [x] **AC17 — Nil DB refuses in both modes (corrected re-bar of AC3; AC3 stays byte-identical). (R3)** Named test `TestLiveSessionBootReasonNilDBRefusesInBothModes` in the same file: calls the reason function with a nil `*bun.DB` under `production=false` and `production=true`, asserting a non-empty reason in each; no checker invocation is required. Pass bar (single outcome, captured output, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionBootReasonNilDBRefusesInBothModes$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionBootReasonNilDBRefusesInBothModes' && echo OK
```

  → exit 0 with `OK` and the literal `--- PASS: TestLiveSessionBootReasonNilDBRefusesInBothModes` line in captured output; executed green 2026-11-27 (see Verification).

- [x] **AC18 — Empty NATS URL refuses in both modes (corrected re-bar of AC4; AC4 stays byte-identical). (R3)** Named test `TestLiveSessionBootReasonEmptyNATSRefusesInBothModes` in the same file: calls the reason function with a non-nil DB, a blank/whitespace NATS URL and both `production` values, asserting a non-empty reason in each; no checker invocation is required. Pass bar (single outcome, captured output, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionBootReasonEmptyNATSRefusesInBothModes$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionBootReasonEmptyNATSRefusesInBothModes' && echo OK
```

  → exit 0 with `OK` and the literal `--- PASS: TestLiveSessionBootReasonEmptyNATSRefusesInBothModes` line in captured output; executed green 2026-11-27 (see Verification).

- [x] **AC19 — Dev boot reaches relay and consumer on the unqualified venue (corrected re-bar of AC5; AC5 stays byte-identical). (R4)** Named test `TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue` in the same file: `cfg.Env` is a non-prod value, `deps.rlsCheck` returns a superuser/BYPASSRLS venue, and injected `jsFactory`/`ensureStream`/`runRelay`/`runConsumer` seams record that execution reaches `deps.runRelay` and `deps.runConsumer` (the start outcome). Pass bar (single outcome, captured output, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue' && echo OK
```

  → exit 0 with `OK` and the literal `--- PASS: TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue` line in captured output; executed green 2026-11-27 (see Verification). This is the focused hermetic proof in place of a full real-outbox→workflow-chain run.

- [x] **AC20 — Production boot refuses the unqualified venue (corrected re-bar of AC6; AC6 stays byte-identical). (R4)** Named test `TestLiveSessionTriggerProdRefusesUnqualifiedVenue` in the same file: `cfg.Env="prod"`, the same unqualified fake checker, and the `deps.fatal` seam records one fatal refusal while `deps.runRelay`/`deps.runConsumer` are not invoked (the refuse outcome). Pass bar (single outcome, captured output, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionTriggerProdRefusesUnqualifiedVenue$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionTriggerProdRefusesUnqualifiedVenue' && echo OK
```

  → exit 0 with `OK` and the literal `--- PASS: TestLiveSessionTriggerProdRefusesUnqualifiedVenue` line in captured output; executed green 2026-11-27 (see Verification).

- [x] **AC21 — Relaxed-venue flag allows the unqualified venue in dev (corrected re-bar of AC7; AC7 stays byte-identical). (R5) (R8)** Named test `TestLiveSessionBootReasonRelaxedVenueFlagInDev` in the same file: non-prod `cfg.Env`, the flag set to exactly `1` via `t.Setenv` using the new exported config constant for `CSPRNG_LIVE_SESSION_RELAXED_VENUE`, a non-nil `new(bun.DB)`, a non-blank NATS URL and a fake checker returning `db.RLSVenue{Superuser: true, BypassRLS: true}`; assert the returned reason is `""` (start allowed). Pass bar (single outcome, captured output, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionBootReasonRelaxedVenueFlagInDev$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionBootReasonRelaxedVenueFlagInDev' && echo OK
```

  → exit 0 with `OK` and the literal `--- PASS: TestLiveSessionBootReasonRelaxedVenueFlagInDev` line in captured output; executed green 2026-11-27 (see Verification). The R5/R8 citations are those the decision log assigns to AC11, AC7's replacement bar.

- [x] **AC22 — Prod + flag=1 returns a non-empty refusal reason (corrected re-bar of AC8; AC8 stays byte-identical). (R6) (R8)** Named test `TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd` in the same file: production `cfg.Env` (`prod`), the flag set to `1`, the same unqualified fake venue and inputs; assert the returned reason is non-empty (fail-closed). Pass bar (single outcome, captured output, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd' && echo OK
```

  → exit 0 with `OK` and the literal `--- PASS: TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd` line in captured output; executed green 2026-11-27 (see Verification). The R6/R8 citations are those the decision log assigns to AC13, AC8's replacement bar.

- [x] **AC23 — Flag absent keeps the strict venue gate in dev (corrected re-bar of AC9; AC9 stays byte-identical). (R7)** Named test `TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue` in the same file: non-prod `cfg.Env`, the flag unset (empty default), non-nil DB, non-blank NATS and the same unqualified fake checker; assert the returned reason is non-empty (the strict `db.CheckRLSVenue` gate still applies). Pass bar (single outcome, captured output, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue' && echo OK
```

  → exit 0 with `OK` and the literal `--- PASS: TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue` line in captured output; executed green 2026-11-27 (see Verification). The R7 citation is that the decision log assigns to AC14, AC9's replacement bar.

- [x] **AC24 — Prod + flag=1 takes the FATAL refuse path, not warn-and-skip (corrected re-bar of AC10; AC10 stays byte-identical). (R6) (R8)** Named test `TestLiveSessionTriggerRelaxedFlagProdRefusesBoot` in the same file: `cfg.Env="prod"`, the flag set to exactly `1` via `t.Setenv` using the new exported config constant for `CSPRNG_LIVE_SESSION_RELAXED_VENUE`, the unqualified fake checker, and an injected `deps.fatal` fake hook; assert the fake fatal hook records one fatal refusal with the production refusal reason (not a warn), and that `deps.runRelay` / `deps.runConsumer` are not invoked. Pass bar (single outcome, captured output, positive guard):

```
cd apps/core && out=$(go test ./internal/server -run '^TestLiveSessionTriggerRelaxedFlagProdRefusesBoot$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestLiveSessionTriggerRelaxedFlagProdRefusesBoot' && echo OK
```

  → exit 0 with `OK` and the literal `--- PASS: TestLiveSessionTriggerRelaxedFlagProdRefusesBoot` line in captured output; executed green 2026-11-27 (see Verification). This is the explicit fail-closed/fatal proof; the R6/R8 citations are those the decision log carries for AC10 via AC13.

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

Amendment RED-at-HEAD evidence (executed 2026-11-27, read-only, no code changed; HEAD `845ba93a242942cdd29eff0d7cd050a605a30ef3`): each AC7–AC10 named test was probed at the current HEAD and is **absent**, so its bar is RED (no `--- PASS:` line can fire). Executed commands and observed outputs:

```
cd apps/core && go test ./internal/server -run '^TestLiveSessionBootReasonRelaxedVenueFlagInDev$' -count=1 -v
  → testing: warning: no tests to run
  → ok  github.com/csprng/core/internal/server  0.013s [no tests to run]
  → grep -q -- '--- PASS: TestLiveSessionBootReasonRelaxedVenueFlagInDev' → exit 1 (no PASS line)
cd apps/core && go test ./internal/server -run '^TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd$' -count=1 -v
  → testing: warning: no tests to run
  → ok  github.com/csprng/core/internal/server  0.013s [no tests to run]
  → grep -q -- '--- PASS: TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd' → exit 1 (no PASS line)
cd apps/core && go test ./internal/server -run '^TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue$' -count=1 -v
  → testing: warning: no tests to run
  → ok  github.com/csprng/core/internal/server  0.013s [no tests to run]
  → grep -q -- '--- PASS: TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue' → exit 1 (no PASS line)
cd apps/core && go test ./internal/server -run '^TestLiveSessionTriggerRelaxedFlagProdRefusesBoot$' -count=1 -v
  → testing: warning: no tests to run
  → ok  github.com/csprng/core/internal/server  0.013s [no tests to run]
  → grep -q -- '--- PASS: TestLiveSessionTriggerRelaxedFlagProdRefusesBoot' → exit 1 (no PASS line)
```

All four bars are RED at HEAD as required: the named fixtures do not exist yet, so no `--- PASS:` guard can fire. They turn green only when `backend-dev` lands the named tests; at close the bar executes each AC1–AC10 verbatim with a positive `--- PASS:` guard. No service, venue or infra was started by this probe.
**PASS-1 fix-set RED-at-HEAD evidence (executed 2026-11-27, read-only, no code or ADR changed; HEAD `02a4b8757b2e103cfaea9446f7fee17997ab3cda`).** Each new named bar above was executed verbatim at the current HEAD and is RED because the named fixture does not exist yet. Observed for each: `testing: warning: no tests to run`, `ok github.com/csprng/core/internal/server 0.013s [no tests to run]` (0.014s for AC11 and AC13), the `grep -Fq -- '--- PASS: <name>'` guard returning exit 1 with no `--- PASS:` line, and overall exit 1:

```
AC11  TestLiveSessionBootReasonRelaxedVenueFlagInDevStartAllowed        → no tests to run / no PASS line / exit 1
AC12  TestLiveSessionTriggerRelaxedFlagInDevStartsRelayConsumer         → no tests to run / no PASS line / exit 1
AC13  TestLiveSessionBootReasonProdFlagOneReasonRefused                 → no tests to run / no PASS line / exit 1
AC14  TestLiveSessionBootReasonFlagAbsentKeepsStrictVenueCited          → no tests to run / no PASS line / exit 1
```

All four are absence-of-deliverable REDs, not path or syntax errors; they turn green only when `backend-dev` lands the named hermetic tests.

**GREEN state bars at the same HEAD (executed, read-only).** (1) Code-anchor probe printed `893:func liveSessionBootReason(ctx context.Context ...`, `934:production := cfg != nil && isProductionEnvironment(cfg.Env)`, `949:refuse := func(reason string) func()`, `952:liveSessionFatal(deps, "server: live.session boot refused"...)`, `959:if reason := liveSessionBootReason(ctx, publicDB, natsURL, deps.rlsCheck); reason != ""` and `OK` — confirming the authoritative check-order paragraph's anchors. (2) ADR probe confirmed `0842e237` is an ancestor of HEAD, that ADR-052 carries the exact phrase "no new env name or opt-in flag" and that `production bool` occurs twice — confirming the landed disclosure's superseded posture; no ADR byte was edited by this fix set. (3) Read-only gates after the fix set: `node scripts/gate-doc-integrity.mjs --quiet` REGRESSION=0, VERDICT PASS; `node scripts/gate-ticket-uniqueness.mjs` 693 files / 399 numeric IDs / 0 duplicates, PASS; `node scripts/gate-ticket-index-order.mjs --quiet` VIOLATIONS=0, PASS; `node scripts/gate-ticket-required-sections.mjs --quiet` REGRESSION=0, PASS; `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` REGRESSION=0, PASS (the corpus-wide run's TKT-353 REGRESSION and TKT-135 HISTORICAL-DISCLOSED F4 findings belong to another lane's files and are disclosed, not repaired here); `node scripts/gate-session-stamp-order.mjs` 0 violations, PASS; `node scripts/gate-session-stamp-future.mjs --quiet` AHEAD=0, PASS; `node scripts/gate-adr-review-integrity.mjs --quiet` REGRESSION=0, PASS. No service, venue, ADR or code was touched by this fix-set probe.

**Count note by addition.** The authoritative close set is AC1–AC14 with the dispositions in the decision log; every earlier "six named cases", "six bars", "6/6", "ten bars" and "ten boxes" line is LANDED HISTORY and stays byte-identical.
**Timing disclosure by addition (2026-11-27).** The exact pass bars copied from AC11–AC14 were re-executed at the same HEAD during this fix set; each exited 1 with `testing: warning: no tests to run` and no `--- PASS:` line. The `-v` package duration varied between runs (AC11/AC12/AC14 printed `0.014s` and AC13 `0.013s` on the re-run; the earlier probe printed `0.013s`/`0.014s` for different bars). Duration is nondeterministic and is not part of the guard — only the positive `--- PASS:` line and exit code are.

**Implementer close evidence (by addition, 2026-11-27, backend-dev).** All 14 named fixtures were added at code commit `36955830d822cacc7cebd4d7fccc4eba856ba45c`; each pinned AC bar was executed verbatim at that commit and emitted its exact positive guard line:

```
AC1  --- PASS: TestLiveSessionBootReasonDevAllowsUnqualifiedVenue (0.00s)
AC2  --- PASS: TestLiveSessionBootReasonProdRefusesUnqualifiedVenue (0.00s)
AC3  --- PASS: TestLiveSessionBootReasonNilDBRefusesInBothModes (0.00s)
AC4  --- PASS: TestLiveSessionBootReasonEmptyNATSRefusesInBothModes (0.00s)
AC5  --- PASS: TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue (0.00s)
AC6  --- PASS: TestLiveSessionTriggerProdRefusesUnqualifiedVenue (0.00s)
AC7  --- PASS: TestLiveSessionBootReasonRelaxedVenueFlagInDev (0.00s)
AC8  --- PASS: TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd (0.00s)
AC9  --- PASS: TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue (0.00s)
AC10 --- PASS: TestLiveSessionTriggerRelaxedFlagProdRefusesBoot (0.00s)
AC11 --- PASS: TestLiveSessionBootReasonRelaxedVenueFlagInDevStartAllowed (0.00s) + OK, exit 0
AC12 --- PASS: TestLiveSessionTriggerRelaxedFlagInDevStartsRelayConsumer (0.00s) + OK, exit 0
AC13 --- PASS: TestLiveSessionBootReasonProdFlagOneReasonRefused (0.00s) + OK, exit 0
AC14 --- PASS: TestLiveSessionBootReasonFlagAbsentKeepsStrictVenueCited (0.00s) + OK, exit 0
```

**Bar-construction disclosure (not a test failure).** AC1–AC10's pinned shape `go test … | tee /dev/stderr | grep -q -- '--- PASS: …'` under `bash -o pipefail` exits 141 in this harness even with a green test: `grep -q` closes the pipe on the first match, so `tee` takes SIGPIPE writing the trailing `PASS`/`ok` lines (the tool's redirected fd 2 also makes `/dev/stderr` unopenable on a direct invocation). No AC text was edited by this lane. The same ten `go test` commands were re-run with the identical literal needle applied to captured output; all ten exited 0 with `PASS-line=yes`, overall exit 0:

```
CORROBORATED TestLiveSessionBootReasonDevAllowsUnqualifiedVenue exit=0 PASS-line=yes
CORROBORATED TestLiveSessionBootReasonProdRefusesUnqualifiedVenue exit=0 PASS-line=yes
CORROBORATED TestLiveSessionBootReasonNilDBRefusesInBothModes exit=0 PASS-line=yes
CORROBORATED TestLiveSessionBootReasonEmptyNATSRefusesInBothModes exit=0 PASS-line=yes
CORROBORATED TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue exit=0 PASS-line=yes
CORROBORATED TestLiveSessionTriggerProdRefusesUnqualifiedVenue exit=0 PASS-line=yes
CORROBORATED TestLiveSessionBootReasonRelaxedVenueFlagInDev exit=0 PASS-line=yes
CORROBORATED TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd exit=0 PASS-line=yes
CORROBORATED TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue exit=0 PASS-line=yes
CORROBORATED TestLiveSessionTriggerRelaxedFlagProdRefusesBoot exit=0 PASS-line=yes
corroboration-exit=0
```

**Scoped toolchain and gates (executed at the code commit):**

```
cd apps/core && go build ./...                                  → exit 0 (BUILD_OK)
cd apps/core && go vet ./...                                    → exit 0 (VET_OK)
cd apps/core && go tool staticcheck -checks SA1019 ./internal/server/... → exit 0, 0 findings
gofmt -l <the three landing files>                              → no output (clean)
cd apps/core && go test ./internal/server -run '^TestLiveSession' -count=1 -v → PASS, ok (8 pre-existing + 14 new named cases)
node scripts/gate-doc-integrity.mjs --quiet                     → REGRESSION=0, VERDICT: PASS (post-edit re-run below)
node scripts/gate-ticket-uniqueness.mjs                         → 693 files / 399 numeric IDs / 0 duplicates, PASS
node scripts/gate-ticket-index-order.mjs --quiet                → VIOLATIONS=0, PASS
```

**Follow-up for backend-testing (not this lane's gate):** `go test ./internal/server -count=1` reports four unrelated failures — `TestComposedSearchDenialWritesOneDenyPathAuditRecord` and `TestComposedSearchWritesAuditRow` need `CSPRNG_RLS_TEST_DATABASE_URL`; `TestNewJourneyServiceSettleTargetsServiceStore` and `TestMintReadsResolvedIDMembershipsDigest` belong to other lanes' uncommitted edits in `internal/server` / `internal/authz`. None calls `liveSessionBootReason` or `startLiveSessionTrigger`; none was touched by this slice.

**Testing-gate verification by addition (2026-11-27, backend-testing).** Executed at committed HEAD `f4e0aba8a26ab0daaf494a27988e8bf42dfa8d83` (all four TKT-408 landing commits above are ancestors). The shared tree carried many foreign lanes' modifications; no foreign path was read, written, staged or committed by this gate, and every pre-existing row, AC box, decision row and `Status` in this ticket is byte-unchanged.

1. **Scoped suite with coverage (exit 0):**
```
cd apps/core && go test ./internal/server/ -count=1 -coverprofile=tmp/tkt408.cover -run '^TestLiveSession'
  → ok  github.com/csprng/core/internal/server  0.026s  coverage: 3.4% of statements
  → EXIT=0
cd apps/core && go tool cover -func=tmp/tkt408.cover
  → live_session_trigger.go:897  liveSessionBootReason   90.5%
  → live_session_trigger.go:933  liveSessionFatal        75.0%
  → live_session_trigger.go:946  startLiveSessionTrigger 64.6%
  → total: (statements) 3.4%  |  EXIT=0
```
Coverage-vs-floor disclosure: the 3.4% is whole-package statement coverage under the narrow `-run '^TestLiveSession'` subset (only 22 of the package's many tests execute), not a full-suite figure. The 60% `internal/` floor is a full-suite measure; every production function this ticket touched is above it (90.5% / 75.0% / 64.6%). A valid full-suite coverage percentage is not obtainable at this HEAD because the package suite is RED on four foreign failures (item 2); none was fixed by this gate.

2. **Full package suite — RED on four foreign failures, disclosed and NOT fixed:**
```
cd apps/core && go test ./internal/server/ -count=1
--- FAIL: TestComposedSearchDenialWritesOneDenyPathAuditRecord (0.00s)
    deny_path_telemetry_test.go:71: CSPRNG_RLS_TEST_DATABASE_URL is not set; cannot run the deny-path record test
--- FAIL: TestComposedSearchWritesAuditRow (0.00s)
    pipeline_wiring_observability_test.go:124: CSPRNG_RLS_TEST_DATABASE_URL is not set; cannot run audit row test
--- FAIL: TestNewJourneyServiceSettleTargetsServiceStore (0.00s)
    journey_grpc_settle_test.go:108: status = "provisioning", want active: settle hook must target the service store
--- FAIL: TestMintReadsResolvedIDMembershipsDigest (0.00s)
    tenant_identity_email_shafirst_test.go:147: rpc error: code = Unauthenticated desc = invalid or expired token
FAIL  github.com/csprng/core/internal/server  28.356s
```
Two need `CSPRNG_RLS_TEST_DATABASE_URL`; two come from other lanes' uncommitted edits in `internal/server` / `internal/authz`. None calls `liveSessionBootReason` or `startLiveSessionTrigger`; none was touched by this slice.

3. **All 14 named tests with `-v`, literal `--- PASS:` asserted per test — 14/14 green, go test exit 0:**
```
cd apps/core && go test ./internal/server/ -count=1 -v -run '^(<all 14 exact names>)$'
  → go_test_exit=0; grep -cF -- '--- PASS: TestLiveSession' = 14
  PASS-LINE=yes  TestLiveSessionBootReasonDevAllowsUnqualifiedVenue
  PASS-LINE=yes  TestLiveSessionBootReasonProdRefusesUnqualifiedVenue
  PASS-LINE=yes  TestLiveSessionBootReasonNilDBRefusesInBothModes
  PASS-LINE=yes  TestLiveSessionBootReasonEmptyNATSRefusesInBothModes
  PASS-LINE=yes  TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue
  PASS-LINE=yes  TestLiveSessionTriggerProdRefusesUnqualifiedVenue
  PASS-LINE=yes  TestLiveSessionBootReasonRelaxedVenueFlagInDev
  PASS-LINE=yes  TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd
  PASS-LINE=yes  TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue
  PASS-LINE=yes  TestLiveSessionTriggerRelaxedFlagProdRefusesBoot
  PASS-LINE=yes  TestLiveSessionBootReasonRelaxedVenueFlagInDevStartAllowed
  PASS-LINE=yes  TestLiveSessionTriggerRelaxedFlagInDevStartsRelayConsumer
  PASS-LINE=yes  TestLiveSessionBootReasonProdFlagOneReasonRefused
  PASS-LINE=yes  TestLiveSessionBootReasonFlagAbsentKeepsStrictVenueCited
```

4. **AC1–AC10 — literal-bar SIGPIPE defect (executed evidence), needle corroborated on captured output.** The literal pinned bar shape `go test … | tee /dev/stderr | grep -q -- '--- PASS: …'` under `bash -o pipefail` exits 141 on a GREEN test: `grep -q` closes the pipe at the first match, so `tee` takes SIGPIPE (128+13), and this harness's redirected fd 2 also makes `/dev/stderr` unopenable (`tee: /dev/stderr: No such device or address`). This is a bar-construction defect, not a test failure; no AC text was edited. Executed AC1 and AC10 verbatim (exit 141 each):
```
bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionBootReasonDevAllowsUnqualifiedVenue$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionBootReasonDevAllowsUnqualifiedVenue'
SH
  → tee: /dev/stderr: No such device or address  |  LITERAL_AC1_BAR_EXIT=141
bash -o pipefail <<'SH'
go test ./internal/server -run '^TestLiveSessionTriggerRelaxedFlagProdRefusesBoot$' -count=1 -v | tee /dev/stderr | grep -q -- '--- PASS: TestLiveSessionTriggerRelaxedFlagProdRefusesBoot'
SH
  → tee: /dev/stderr: No such device or address  |  LITERAL_AC10_BAR_EXIT=141
```
Each of the ten AC1–AC10 underlying `go test` commands was re-run with the identical literal needle applied to captured output; all ten exited 0 with `PASS-line=yes` (10/10 green):
```
CORROBORATED TestLiveSessionBootReasonDevAllowsUnqualifiedVenue                go_test_exit=0 PASS-line=yes
CORROBORATED TestLiveSessionBootReasonProdRefusesUnqualifiedVenue              go_test_exit=0 PASS-line=yes
CORROBORATED TestLiveSessionBootReasonNilDBRefusesInBothModes                  go_test_exit=0 PASS-line=yes
CORROBORATED TestLiveSessionBootReasonEmptyNATSRefusesInBothModes              go_test_exit=0 PASS-line=yes
CORROBORATED TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue  go_test_exit=0 PASS-line=yes
CORROBORATED TestLiveSessionTriggerProdRefusesUnqualifiedVenue                 go_test_exit=0 PASS-line=yes
CORROBORATED TestLiveSessionBootReasonRelaxedVenueFlagInDev                    go_test_exit=0 PASS-line=yes
CORROBORATED TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd            go_test_exit=0 PASS-line=yes
CORROBORATED TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue               go_test_exit=0 PASS-line=yes
CORROBORATED TestLiveSessionTriggerRelaxedFlagProdRefusesBoot                  go_test_exit=0 PASS-line=yes
```

5. **AC11–AC14 bars run verbatim — 4/4 exit 0 with `OK` and the exact `--- PASS:` line:**
```
AC11 exit=0 OK_count=1  (--- PASS: TestLiveSessionBootReasonRelaxedVenueFlagInDevStartAllowed)
AC12 exit=0 OK_count=1  (--- PASS: TestLiveSessionTriggerRelaxedFlagInDevStartsRelayConsumer)
AC13 exit=0 OK_count=1  (--- PASS: TestLiveSessionBootReasonProdFlagOneReasonRefused)
AC14 exit=0 OK_count=1  (--- PASS: TestLiveSessionBootReasonFlagAbsentKeepsStrictVenueCited)
```
Substantive AC total: **14/14 green** (AC1–AC10 corroborated on captured output; AC11–AC14 verbatim). The ten literal AC1–AC10 bars remain mechanically RED at exit 141 solely from the pinned pipe shape; a separate PM fix pass will add corrected bars, so this gate does not rewrite AC text.

6. **Gates (all read-only, all green):**
```
node scripts/gate-doc-integrity.mjs --quiet          → REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1; VERDICT: PASS; EXIT=0
node scripts/gate-done-ac-ticked.mjs --quiet         → REGRESSION=0 HISTORICAL-DISCLOSED=59;  VERDICT: PASS; EXIT=0
node scripts/gate-audit-placeholder.mjs --quiet      → REGRESSION=0 HISTORICAL-DISCLOSED=43;  VERDICT: PASS; EXIT=0
node scripts/gate-ticket-uniqueness.mjs              → 693 files / 399 numeric IDs / 0 duplicates; VERDICT: PASS; EXIT=0
node scripts/gate-ticket-index-order.mjs --quiet     → SCANNED=693 SKIPPED=62 VIOLATIONS=0; VERDICT: PASS; EXIT=0
```

**Corrected-bar execution evidence (by addition, 2026-11-27, PM cutter; read-only re-bars, no code, ADR, session file, other ticket or status touched).** Each AC15–AC24 bar was executed verbatim from `apps/core` at HEAD `372f27b4c8efae4e1ddcd5f2d9c481c3f046dbff`; all ten exited 0, printed `OK`, and the captured `go test` output carried the exact literal `--- PASS:` line asserted by each `grep -Fq` guard:

```
AC15 exit=0 OK  --- PASS: TestLiveSessionBootReasonDevAllowsUnqualifiedVenue (0.00s)
AC16 exit=0 OK  --- PASS: TestLiveSessionBootReasonProdRefusesUnqualifiedVenue (0.00s)
AC17 exit=0 OK  --- PASS: TestLiveSessionBootReasonNilDBRefusesInBothModes (0.00s)
AC18 exit=0 OK  --- PASS: TestLiveSessionBootReasonEmptyNATSRefusesInBothModes (0.00s)
AC19 exit=0 OK  --- PASS: TestLiveSessionTriggerDevStartsRelayConsumerWithUnqualifiedVenue (0.00s)
AC20 exit=0 OK  --- PASS: TestLiveSessionTriggerProdRefusesUnqualifiedVenue (0.00s)
AC21 exit=0 OK  --- PASS: TestLiveSessionBootReasonRelaxedVenueFlagInDev (0.00s)
AC22 exit=0 OK  --- PASS: TestLiveSessionBootReasonRelaxedVenueFlagRefusedInProd (0.00s)
AC23 exit=0 OK  --- PASS: TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue (0.00s)
AC24 exit=0 OK  --- PASS: TestLiveSessionTriggerRelaxedFlagProdRefusesBoot (0.00s)
```

All 14 named tests are present in `apps/core/internal/server/live_session_trigger_test.go` and passing, matching the testing lane's 14/14 substantively green evidence. **Original-bar 141 evidence (re-probed at the same HEAD):** the ten AC1–AC10 literal `tee` bars were re-run; nine exited 141 on the sweep, and AC8 exited 0 once (the race where `tee` finished before `grep -q` closed the pipe) then exited 141 on all five immediate re-runs, so the pinned form is a nondeterministic SIGPIPE defect and is not a usable close bar. The testing lane's verbatim AC1 and AC10 executions likewise exited 141. None of those ten bars was edited or re-run against changed tests. **Authoritative close set (by addition):** AC1–AC24, with AC1–AC10 SUPERSEDED at close by AC15–AC24 per the decision row (originals byte-identical, boxes ticked on the corrected bars' green evidence) and AC11–AC14 standing on their own captured-output bars. No box was waived and no prior line, box, decision row, `Status`, code, ADR, session log or other ticket was changed by this pass.

**Gate results for this by-addition pass (executed 2026-11-27, all read-only; no gate repaired or rewritten).** `node scripts/gate-doc-integrity.mjs --quiet` → REGRESSION=0, HISTORICAL-DISCLOSED=308, PLACEHOLDER=1, UNDATED=1, VERDICT PASS, EXIT=0; `node scripts/gate-ticket-uniqueness.mjs` → 693 files / 399 numeric IDs / 0 duplicates, PASS; `node scripts/gate-ticket-index-order.mjs --quiet` → SCANNED=693 SKIPPED=62 VIOLATIONS=0, PASS; `node scripts/gate-ticket-required-sections.mjs --quiet` → REGRESSION=0, PASS; `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` → 1 ticket file scanned, REGRESSION=0, PASS (the corpus-wide run reports one foreign F4 REGRESSION on `TKT-353-readonly-preconfigured-fields.md` and a HISTORICAL-DISCLOSED F4 on `TKT-135-opaque-enrollment-regression.md`; both belong to other lanes' files and are disclosed, never repaired here); `node scripts/gate-session-stamp-order.mjs` → 2816 stamps across 85 files, 0 violations, PASS; `node scripts/gate-session-stamp-future.mjs --quiet` → AHEAD=0, PASS; `node scripts/gate-adr-review-integrity.mjs --quiet` → REGRESSION=0, HISTORICAL-DISCLOSED=31, PASS. This pass is PM cutter only: no implementation, dispatch, promotion, QA, close, ADR edit, session-log edit, index edit, other-ticket edit or push.

## Audit (QA result + close-out, binding on new tickets)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-27 | backend-testing | QA gate: scoped suite with coverage (full evidence in the backend-testing row below; landing `0fd35caf705dd6becdff3dad5e570b65c532e460`) | Scoped `go test ./internal/server/ -count=1 -coverprofile=tmp/tkt408.cover -run '^TestLiveSession'` exit 0; whole-package coverage 3.4% under the narrow `-run` subset, every touched function above the 60% floor (`liveSessionBootReason` 90.5%, `liveSessionFatal` 75.0%, `startLiveSessionTrigger` 64.6%); 14/14 named tests green; four foreign full-suite failures disclosed, not fixed |
| 2026-11-27 | backend-qa | Static gate: build, vet, staticcheck, gofmt (full evidence in the backend-qa row below; landing `f6c844b01f15ce0e7388bc0fdc1dd82c8a686c2f`) | `gofmt -l` clean, `go build ./...` exit 0, `go vet ./...` exit 0, `go tool staticcheck -checks SA1019 ./internal/server/ ./internal/config/` exit 0 with 0 findings; added-line audit on `36955830d` clean |
| 2026-11-27 | backend-lead | QA-stage code review — grade A (full seven-criterion row below; landing `24a7961fb1e79bf71c11e25934e29f375f566a0f`) | PASS, grade A with per-criterion findings and executed evidence; implementation-detail grade A+ (B− floor); A floor met; reviewer independent of the implementer |
| 2026-11-27 | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet` (full evidence in the devops-qa row below; landing `0d6eca337fdd46a36416aa4ea50d046454b676f6`) | Exit 0; REGRESSION=0, HISTORICAL-DISCLOSED=308, PLACEHOLDER=1, UNDATED=1; VERDICT PASS; nothing under `docs/` rewritten by this gate |
| 2026-11-27 | backend-lead | Close verdict + landing commits (full SHA list in the close row appended below) | AC1–AC24 ticked, authoritative close set AC1–AC14 per the decision rows; QA gates green, grade A review and final doc-integrity gate cited; `Status` → `done` in this commit |
| 2026-11-27 | backend-dev | Implementer landing: `36955830d822cacc7cebd4d7fccc4eba856ba45c` feat(core): gate live-session dev venue relaxation behind explicit flag | AC1–AC14 executed with exact `--- PASS:` guards (AC11–AC14 exit 0 + `OK`; AC1–AC10 bar SIGPIPE disclosed and corroborated exit 0); build, vet, scoped staticcheck and gofmt clean; no code-review grade filed by this lane (lead-owned, A floor) |
| 2026-11-27 | backend-dev | Evidence commit: `19286cf0f1160175aabc7048e6e860ebddfff10c` docs(tickets): record TKT-408 AC evidence and implementer landing | Ticks AC1–AC14 per the recorded close dispositions and appends the evidence above; no decision row, prior Audit row or Status was changed. Shared-tree disclosure: another lane's concurrently staged edit to `docs/tickets/TKT-207ad-join-only-near-slot-ui.md` was transiently swept into the first attempt at this commit (`c3b76d05727f2189dca6a505107c2f00a2f3e239`); this lane rewrote only its own HEAD commit and returned the foreign file to the working tree, unstaged and byte-unchanged for its owner. No push. |
| 2026-11-27 | backend-testing | Testing gate — suites and AC bars: scoped coverage suite, 14 named `-v` tests, AC1–AC14 bars, four read-only gates | Scoped suite exit 0; whole-package coverage 3.4% under the narrow `-run` subset, with every ticket-touched function above the 60% floor (`liveSessionBootReason` 90.5%, `liveSessionFatal` 75.0%, `startLiveSessionTrigger` 64.6%). 14/14 named tests emit literal `--- PASS:`; AC11–AC14 bars verbatim exit 0 with `OK`; **AC1–AC10 literal bars exit 141** (SIGPIPE from `grep -q` closing the `tee` pipe plus `/dev/stderr` unopenable in this harness) — bar-construction defect only, each of the ten identical needles corroborated on captured output with exit 0 and `PASS-line=yes`, giving 14/14 substantive green. Full `go test ./internal/server/ -count=1` RED on four foreign failures (two need `CSPRNG_RLS_TEST_DATABASE_URL`, two from other lanes' edits), disclosed and not fixed. Gates: doc-integrity REGRESSION=0 PASS, done-ac-ticked REGRESSION=0 PASS, audit-placeholder REGRESSION=0 PASS, uniqueness 693 files / 399 IDs / 0 duplicates PASS, index-order VIOLATIONS=0 PASS. No grade filed by this lane (lead-owned, A floor); AC boxes, decision rows, prior Audit rows and Status untouched; no push. |
| 2026-11-27 | backend-qa | Static gate — build, vet, staticcheck, gofmt, added-line audit (verifier backend-qa, HEAD aedb0361a364e0ad9a654fbf1ebc61110983775e) | Verdict: Static gate — build, vet, staticcheck, gofmt, added-line audit — PASS. Commands/exits (from apps/core, verbatim): `gofmt -l internal/config/config.go internal/server/live_session_trigger.go internal/server/live_session_trigger_test.go` → no output, exit 0; `go build ./...` → exit 0; `go vet ./...` → exit 0; `go tool staticcheck -checks SA1019 ./internal/server/ ./internal/config/` → exit 0, 0 findings. Added-line audit on `36955830d` (3 Go files, +333/-5, sole ticket files, `Refs: TKT-408` footer; no ADR or `provider_activated.go` edit): `CSPRNG_LIVE_SESSION_RELAXED_VENUE` declared at `config.go:110` as a name-only exported constant whose value is the env name, read solely via `config.GetEnv(const, "")`; `liveSessionBootReason` carries a final `production bool` (`live_session_trigger.go:897`), universal nil-DB (`:898-900`) and blank-NATS (`:901-903`) guards run first in every venue, flag read only at `:907`; dev + flag `1` returns `""` at `:911`, skipping ONLY the `db.CheckRLSVenue` measurement block (`:914-915`), while flag absent keeps that strict block byte-identical; prod + flag `1` returns non-empty `"relaxed venue opt-in refused in production"` at `:910`, and the unchanged `refuse` closure (`:963-970`) turns that reason FATAL via `liveSessionFatal` at `:966`; `production` is computed at the call site via `isProductionEnvironment` (`:948`) and passed in at `:973`; no runtime tenant-isolation guard, RLS checker, env name, outbox/job/workflow byte or ProviderActivation code changed. AC bars re-executed verbatim at HEAD: AC11–AC14 exit 0, each with `OK` and its literal `--- PASS:` line; AC15–AC24 (corrected re-bars) exit 0, each with `OK` and its literal `--- PASS:` line; 14/14 green. Read-only doc gates: `node scripts/gate-doc-integrity.mjs --quiet` REGRESSION=0, VERDICT PASS, exit 0; `gate-ticket-uniqueness.mjs` 693 files / 399 numeric IDs / 0 duplicates, exit 0; `gate-ticket-index-order.mjs --quiet` VIOLATIONS=0, exit 0; `gate-done-ac-ticked.mjs --quiet` REGRESSION=0, PASS, exit 0; `gate-audit-placeholder.mjs --quiet` REGRESSION=0, PASS, exit 0. Disclosures: the ten original AC1–AC10 `tee`/`grep -q` bars exit 141 in this harness from SIGPIPE plus `/dev/stderr` unopenable — a bar-construction defect, SUPERSEDED at close by AC15–AC24, not a test failure; full `go test ./internal/server/ -count=1` is RED on four foreign failures (two need `CSPRNG_RLS_TEST_DATABASE_URL`, two from other lanes' edits), none touching this slice and not fixed here; the shared tree carries many foreign lanes' uncommitted edits and no foreign path was read, written, staged or committed by this gate; this lane is static QA only, no code-review grade filed (lead-owned, A floor), no AC box, decision row, prior Audit row, `Status`, code, ADR or session file edited; no push. |
| 2026-11-27 | backend-lead | QA-stage code review (independent verifier backend-lead; graded on committed code `36955830d822cacc7cebd4d7fccc4eba856ba45c`, A floor; preconditions verified: ticket and all three scope paths clean, every scope file landed under `Refs: TKT-408`, testing and static gate rows green) | Verdict: PASS, grade A. Implementation-detail grade A+ (B− floor). **A Quality:** code commit touches exactly three Go files (+333/-5), reuses the `config.GetEnv` seam (`config.go:162-167`) with no config struct or value added, documents the fail-closed posture at `live_session_trigger.go:893-896`, and is gofmt/build/vet/staticcheck clean per the preceding gate row. **B Pragmatic:** smallest change that meets the Goal - one signature and one call-site argument (`live_session_trigger.go:897`, `:973`), no drive-by; `git diff --stat 3aeddd276..HEAD -- docs/adr/ADR-052-live-session-ownership.md` and the same for `provider_activated.go` are both empty, and no TKT-408 commit names either path, so the ADR and ProviderActivation are byte-unchanged as ruled. **C Secure:** prod + flag=1 returns the class-only reason `relaxed venue opt-in refused in production` at `:910`, and the byte-unchanged `refuse` closure turns it FATAL via `liveSessionFatal` at `:966` - FATAL, never warn-and-skip or silent ignore, asserted by `TestLiveSessionTriggerRelaxedFlagProdRefusesBoot` (fatal hook once, zero warn log, zero relay/consumer, zero client close) and `TestLiveSessionBootReasonProdFlagOneReasonRefused`; flag default off via `GetEnv(const, "") == "1"` at `:907` keeps the strict `db.CheckRLSVenue` block at `:914-930` byte-identical, asserted by `TestLiveSessionBootReasonFlagAbsentKeepsStrictVenue*`; universal nil-DB (`:898-900`) and blank-NATS (`:901-903`) guards run before the flag read in both modes with checker-call-count zero asserted; no tenant-isolation guard, RLS checker, env name other than the authorized one, outbox, job, workflow or PII path changed, and reasons carry no role name, id or token. **D Production-grade:** both modes exercised hermetically - dev flag=1 boots through the `runRelay`/`runConsumer` seams with no DSN, NATS, JetStream or Temporal (`TestLiveSessionTriggerRelaxedFlagInDevStartsRelayConsumer`, `TestLiveSessionBootReasonRelaxedVenueFlagInDevStartAllowed`) and prod flag=1 produces one fatal with zero warn and zero start, so the dev mode is fail-closed against production; the flag is env-configurable through the config seam and the code is deployable as committed; no new adapter is needed because this is boot posture only, and the real-venue full-chain proof is deliberately out of scope with recorded reasoning (ticket Verification :372, Risks :606, Prerequisites item 3 :100), so mode parity is met without durable-cluster iteration. **E Testability:** 14 named deterministic `t.Setenv`/fake-seam fixtures with buffered-channel and checker-count assertions, negative paths for nil DB, blank NATS, flag absent and prod flag-on; testing row records `liveSessionBootReason` at 90.5 percent coverage and 14/14 literal `--- PASS:` lines, with no new path left untested. **F Goal and Scope:** R1-R8 and AC1-AC24 delivered, no stub and no contract drift; the ten exit-141 results are a disclosed `tee`/`grep -q` SIGPIPE bar-construction defect, superseded verbatim by AC15-AC24 (exit 0 with `OK` and the literal needle), not a test failure; the four full-package reds are foreign (two require `CSPRNG_RLS_TEST_DATABASE_URL`, two live in other lanes' files at `deny_path_telemetry_test.go:68`, `pipeline_wiring_observability_test.go:121`, `journey_grpc_settle_test.go:53`, `tenant_identity_email_shafirst_test.go:114`) and `git grep` confirms none references `liveSessionBootReason` or `startLiveSessionTrigger`. **G Hygiene:** no deprecated API, gofmt clean, `go build ./...` and `go vet ./...` exit 0, staticcheck SA1019 zero findings for `internal/server` and `internal/config` per the static row; minor non-blocking observation - the exported constant `CSPRNG_LIVE_SESSION_RELAXED_VENUE` at `config.go:110` is ALL_CAPS unlike the sibling `TemporalNamespaceEnv`, but the ticket pins that exact greppable name and no analyzer flags it. No status flip, AC edit, close or push by this lane; devops-qa doc-integrity gate remains the final gate. |
| 2026-11-27 | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` and `node scripts/gate-doc-integrity.mjs --quiet` | Exit 0 on both invocations; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1; VERDICT: PASS — no REGRESSION-class finding; nothing under `docs/` was modified. No REGRESSION attributed to any file, including this ticket; all 308 HISTORICAL-DISCLOSED findings are reported only and never rewritten. Status remains `open`; AC boxes, decision rows and session files untouched; no push. |
| 2026-11-27 | backend-lead | Close verdict — backend-lead (independent closer; no re-grade performed, the PASS grade A review stands at `24a7961fb1e79bf71c11e25934e29f375f566a0f`) | AC1–AC24 ticked; authoritative close set AC1–AC14 per the decision rows (originals superseded by AC11–AC14 and AC15–AC24, byte-identical, none waived). QA rows cited: implementer landing `36955830d822cacc7cebd4d7fccc4eba856ba45c`, evidence `19286cf0f1160175aabc7048e6e860ebddfff10c`, disclosure `f0396acd5934435e34e1948abcd19e6c8a477830`, testing `0fd35caf705dd6becdff3dad5e570b65c532e460`, bar fix `aedb0361a364e0ad9a654fbf1ebc61110983775e`, static `f6c844b01f15ce0e7388bc0fdc1dd82c8a686c2f`, grade A code review `24a7961fb1e79bf71c11e25934e29f375f566a0f`, final gate `0d6eca337fdd46a36416aa4ea50d046454b676f6`; plus cut `732da7a64b45be879bc641245396c45ebe5fe9b8`, flag amendment `02a4b8757b2e103cfaea9446f7fee17997ab3cda`, fix set `c113e8a750739fef9b8c35f239f924cb4a15b753`, promotion `04a91be54898b94e78430ccab9b914163b30c905` — all 12 full SHAs carry `Refs: TKT-408`. Outcome: the explicit dev-only flag `CSPRNG_LIVE_SESSION_RELAXED_VENUE=1` lets the live-session relay/consumer boot on an unqualified dev RLS venue; default-off/empty keeps the strict `db.CheckRLSVenue` gate; production plus the flag is FATAL via the unchanged `refuse` closure and `liveSessionFatal`, never warn-and-skip or silent ignore; no runtime tenant-isolation guard, RLS checker, outbox/job/workflow byte, ProviderActivation code or ADR edit; the dev outbox row can now be drained and `LiveSessionWorkflow` started. Close-verification gates re-run at HEAD `0d6eca337fdd46a36416aa4ea50d046454b676f6` before this flip: `node scripts/gate-doc-integrity.mjs --quiet` REGRESSION=0 VERDICT PASS EXIT=0, `node scripts/gate-done-ac-ticked.mjs --quiet` REGRESSION=0 VERDICT PASS EXIT=0, `node scripts/gate-audit-placeholder.mjs --quiet` REGRESSION=0 VERDICT PASS EXIT=0; the five unfilled template Audit rows were filled from the already-recorded QA evidence in this same commit so the close flip stays gate-green. Residuals disclosed, not repaired: four unrelated `internal/server` full-suite test reds (two need `CSPRNG_RLS_TEST_DATABASE_URL`, two belong to other lanes' uncommitted edits); AC1–AC10 literal `tee`/`grep -q` bars exit 141 from SIGPIPE and were superseded by corrected captured-output bars AC15–AC24; no real-venue outbox-to-workflow smoke test (the focused hermetic seam proof is authoritative); ADR-052 D9's landed disclosure at `0842e2374f901f37450e63864d94ff1794384929` describes the superseded environment-derived `production bool` design, but the ADR is byte-unchanged per the user's "do not amend the ADR, only record the posture in the ticket" ruling, and this ticket's decision log is authoritative. No push. |

Every landing commit for this ticket is listed here with its full SHA and one-line scope note at close; no SHA, no traceability; no traceability, no close.

## Files touched (TKT-408)

| File | Date | Commit |
| ---- | ---- | ------ |
| `apps/core/internal/server/live_session_trigger.go` | pending landing | pending landing |
| `apps/core/internal/server/live_session_trigger_test.go` | pending landing | pending landing |
| `apps/core/internal/config/config.go` | 2026-11-27 | `36955830` (Refs: TKT-408) |
| `apps/core/internal/server/live_session_trigger.go` | 2026-11-27 | `36955830` (Refs: TKT-408) |
| `apps/core/internal/server/live_session_trigger_test.go` | 2026-11-27 | `36955830` (Refs: TKT-408) |

Rows are filled at landing time with the short SHA from `git log --oneline` and the `Refs: TKT-408` footer; this cut touches only this ticket file, the index row and the session log. The architect's ADR-052 disclosure and the closer's TKT-207ab note are owed in other lanes and are appended to those files by their owners.

## Risks / open questions

- The ADR-052 D9 disclosure is a hard prerequisite: if `architect` has not appended it, implementation must not land. No agent may set or amend an ADR status here.
- The `production` boolean uses the existing `isProductionEnvironment` classifier, so `staging` is treated as production. If the dev venue is ever given `Env=staging`, it will still fail closed — intentional, no new env name.
- A full outbox-row→workflow-start proof on a real venue is deliberately out of scope; AC5's focused seam proof is authoritative. If a later ticket wants the end-to-end proof, it opens its own ticket rather than widening this one.
- The exact production-code line count is unknown at cut; regardless of the count, RLS/tenant isolation forces the full code review.
- Shared-tree hazard: the README index and the session file are owned records; this cut adds one row and one timestamped section by addition only, and must not sweep another lane's uncommitted hunks into its commits.
- **By addition (2026-11-27) — ADR posture and count supersession.** The first risk above ("The ADR-052 D9 disclosure is a hard prerequisite") is LANDED HISTORY: the disclosure landed at `0842e237` and describes the superseded environment-derived design with "no new env name or opt-in flag". Per the user's ruling the ADR is untouched and no new disclosure is owed or permitted; this ticket's decision log is authoritative and implementation is not blocked on any ADR edit. The second risk's "no new env name" clause is SUPERSEDED by the authorized flag seam; `staging` still classifies as production and is unaffected. The authoritative close set is AC1–AC14 with the dispositions recorded in the decision log; all older counts are landed history.
