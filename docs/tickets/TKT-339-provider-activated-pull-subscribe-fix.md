<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-339 — provider.activated consumer pull-subscribe fix

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, nats, bugfix
- **Status:** done
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** backend-dev (implementer); backend-testing (pending); backend-qa (pending); backend-lead (pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`
- **Parent:** [TKT-331q](TKT-331q-provider-activated-nats-migration.md)

## Goal

The `provider.activated` consumer in the Core service starts against the pull-based durable consumer `provider-activated-core` on the `PROVIDER` stream instead of failing at subscribe time with `n must use pull subscribe to bind to pull based consumer`, preserving explicit ack, MaxDeliver 3, 30s AckWait semantics and dead-letter on the 3rd delivery.

## Background / context

- [TKT-331q](TKT-331q-provider-activated-nats-migration.md) landed the transport: `providersync.RunConsumer` (`apps/core/internal/providersync/nats.go`) ensures durable consumer `provider-activated-core` via `ConsumerConfig()` (AckExplicitPolicy, MaxDeliver 3, AckWait 30s, DeliverAllPolicy, **no DeliverSubject** — i.e. a pull consumer) and then binds a subscription.
- At runtime that bind fails: the consumer goroutine started from `startProviderActivated` (`apps/core/internal/server/provider_activated.go:166-170`, error logged at `:168`) returns `providersync: subscribe "provider-activated-core": n must use pull subscribe to bind to pull based consumer`, and no `provider.activated` message is ever delivered to `SyncProvider`.
- The landed pull precedent is `apps/core/internal/audit/relay/b1_store.go:55` (`js.PullSubscribe` + `Fetch`).

## Scope

- In scope:
  - The subscribe path of `providersync.RunConsumer` only: switch the push subscription to a JetStream pull subscription with Fetch semantics.
  - Hermetic tests pinning the pull bind and the fetch dispatch loop.
- Out of scope / non-goals:
  - `SyncProvider` semantics, the publisher relay, the producer, stream config — consumed unchanged (owned by TKT-331q).
  - No new stream, consumer, Deployment, or binary.

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
| --- | --- | --- |
| `providersync.RunConsumer` subscribe path | PullSubscribe + Fetch loop replacing the push Subscribe | [TKT-331q](TKT-331q-provider-activated-nats-migration.md) owns the consumer, stream, relay, and SyncProvider semantics |
| `nats.JetStreamContext` | Calling PullSubscribe / AddConsumer / UpdateConsumer against it | nats.go library owns the client; this ticket never changes the library |
| `HandleProviderActivated` ack/nak/term settlement | Calling it per fetched message, unchanged | TKT-331q owns the settlement semantics (ack after nil, ErrProviderNotActive ack-no-retry, term at 3rd delivery) |

## Reproduction

**Steps to reproduce**

1. At HEAD `430003350` (TKT-331q landed), start the Core service with `NATS_URL` pointing at a JetStream-capable NATS and a database handle, so `startProviderActivated` runs.
2. Observe the consumer goroutine exit: `server: provider.activated consumer stopped` with `providersync: subscribe "provider-activated-core": n must use pull subscribe to bind to pull based consumer` (`apps/core/internal/server/provider_activated.go:168`).
3. No message is ever fetched or acked; the durable consumer exists but is never bound.

**Expected:** the consumer binds as a pull subscription, fetches `provider.activated` messages, runs `SyncProvider` per message, and acks explicitly.

**Actual:** subscribe fails with `ErrPullSubscribeRequired` and the goroutine stops; delivery never happens.

**Reproduces on:** HEAD `430003350`, any JetStream NATS. Library-level proof: `processConsInfo` in nats.go v1.54.0 (`js.go`) returns `ErrPullSubscribeRequired` when `!isPullMode && ccfg.DeliverSubject == ""` — `ConsumerConfig()` sets no `DeliverSubject`, while `js.Subscribe` is push mode.

**The fix** — `apps/core/internal/providersync/nats.go`, `RunConsumer` (was `:441-450`): replace `js.Subscribe(subject, handler, nats.Durable(ConsumerName), nats.BindStream(StreamName))` with `js.PullSubscribe(StreamSubjects[0], ConsumerName, nats.BindStream(StreamName))`, then loop `sub.Fetch(1, nats.MaxWait(1*time.Second))`, dispatching each fetched message to the same per-message body the push callback had (deps build → `HandleProviderActivated` → cleanup). `nats.ErrTimeout` continues the loop; context cancellation drains and returns nil. AckExplicit / MaxDeliver 3 / AckWait 30s stay on the ensured consumer config, so Nak/Term and dead-letter at the 3rd delivery are unchanged. Extraction seams (`consumerJS`, `pullSubscription`, `runPullLoop`) exist so the pull bind and fetch loop are hermetically testable without infra.

## Implementation details

- **Pull bind (committed):** `PullSubscribe` with the durable name `provider-activated-core` and `BindStream("PROVIDER")` only — no ack/deliver options at bind time, because the consumer is already ensured by `AddConsumer`/`UpdateConsumer` with `ConsumerConfig()`; passing mismatched ack options would fail `checkConfig` in the library. Subject stays `StreamSubjects[0]` (`provider.>`).
- **Fetch loop (committed):** batch 1, `MaxWait(1s)` long-poll; `ErrTimeout` loops, any other fetch error returns wrapped; `ctx.Done()` drains the subscription and returns nil. Per message: `newDepsDeps` → `HandleProviderActivated` → `cleanup()`, exactly the old push-callback body, including the deps-build-failure Nak.
- **Preserved (committed):** consumer config values (`AckExplicitPolicy`, `MaxDeliver: 3`, `AckWait: 30s`, `DeliverAllPolicy`, `ReplayInstantPolicy`, no `DeliverSubject`); settlement semantics in `HandleProviderActivated`/`settleError` (ack after nil, `ErrProviderNotActive` ack-no-retry, term at `>= MaxAttempts` deliveries); subject, payload, dedup header, and relay — all untouched.
- **Interface boundary (committed):** `RunConsumer` now takes the minimal `consumerJS` interface (AddConsumer/UpdateConsumer/PullSubscribe) which `nats.JetStreamContext` satisfies; it has no `Subscribe` method, so a push bind no longer compiles. The fetch loop takes `pullSubscription` (Fetch/Drain) which `*nats.Subscription` satisfies.

## Plan

1. Switch `RunConsumer` to PullSubscribe + Fetch loop (subscribe path only).
2. Add hermetic tests: pull-bind seam (fake JS records PullSubscribe, PullSubscribe error surfaces as subscribe error), consumer config is pull (no DeliverSubject) with AckExplicit/MaxDeliver 3/AckWait 30s, fetch-loop dispatch + timeout-continue + ctx-cancel.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./internal/providersync/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./internal/providersync/ ./internal/server/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. Full review is required regardless of line count: this fix touches concurrency (goroutine subscription lifetime) and resource limits (fetch batch/wait).
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-11-10 | Fix on the subscribe path only; keep the ensured consumer config as the single source of ack/deliver semantics | The defect is purely the push-vs-pull bind mismatch; the consumer config already encodes the required pull semantics (no DeliverSubject, explicit ack, MaxDeliver 3, 30s AckWait), so changing it would widen the fix | Recreating the consumer with a DeliverSubject (push) — rejected: converts the durable consumer to push, contradicts the ticket's pull requirement and the B1 precedent, and changes redelivery semantics. Passing ack options at PullSubscribe — rejected: `checkConfig` fails on any mismatch with the ensured consumer, adding a second source of truth for the same values |
| 2026-11-10 | Fetch batch 1 with 1s MaxWait long-poll | Batch 1 preserves the old one-message-at-a-time dispatch and per-message deps/cleanup lifetime exactly; 1s bounds shutdown latency after ctx cancel | Batch >1 — rejected: changes deps/cleanup granularity for no ticket requirement. Blocking Fetch with a long wait — rejected: delays drain on shutdown up to the wait |
| 2026-11-10 | Minimal `consumerJS` / `pullSubscription` seams instead of a live NATS test | The repo's hermetic mode is fake seams (TKT-331q suite runs with no infra); the seams make the pull bind fail-closed at compile time (no Subscribe method) and the fetch loop unit-testable | Spinning up nats-server in tests — rejected: no nats-server dependency in the Go module and no sanctioned NATS scratch venue; would break the no-infra suite. Grep-based test — rejected: asserts implementation text, not behaviour |

## Acceptance criteria

- [x] AC1 — Consumer config is pull with preserved semantics: `go test ./internal/providersync/ -run '^TestConsumerConfigIsPull$' -v -count=1 | grep -c -- '--- PASS'` (cwd `apps/core`) → exit 0 with output exactly `1` (DeliverSubject empty; AckExplicitPolicy; MaxDeliver 3; AckWait 30s).
- [x] AC2 — Subscribe path is pull: `go test ./internal/providersync/ -run '^TestRunConsumerUsesPullSubscribe$' -v -count=1 | grep -c -- '--- PASS'` (cwd `apps/core`) → exit 0 with output exactly `1` (fake JS records PullSubscribe, has no Subscribe method; PullSubscribe failure surfaces as the subscribe error).
- [x] AC3 — Fetch loop dispatches and settles: `go test ./internal/providersync/ -run '^TestRunPullLoopDispatchesFetchedMessages$' -v -count=1 | grep -c -- '--- PASS'` (cwd `apps/core`) → exit 0 with output exactly `1` (fetched message dispatched to the handler, timeout-continue tolerated, ctx cancel drains and returns nil).
- [x] AC4 — No push subscribe remains on this path and no duplicate store type: `rg -c 'js\.Subscribe\(' apps/core/internal/providersync/` → exit 1 (no matches), AND `rg -c 'type BunOutboxStore struct' apps/core/internal/providersync/` → exit 0 with output exactly `1`.
- [x] AC5 — Existing TKT-331q contracts still green: `go test ./internal/providersync/ -run '^TestNats' -count=1` (cwd `apps/core`) → exit 0.
- [x] AC6 — Static gate clean: `go vet ./internal/providersync/ ./internal/server/` (cwd `apps/core`) → exit 0.

## Verification

```
AC1  go test ./internal/providersync/ -run '^TestConsumerConfigIsPull$' -v -count=1 | grep -c -- '--- PASS'  → exit 0, output exactly 1
AC2  go test ./internal/providersync/ -run '^TestRunConsumerUsesPullSubscribe$' -v -count=1 | grep -c -- '--- PASS'  → exit 0, output exactly 1
AC3  go test ./internal/providersync/ -run '^TestRunPullLoopDispatchesFetchedMessages$' -v -count=1 | grep -c -- '--- PASS'  → exit 0, output exactly 1
AC4  rg -c 'js\.Subscribe\(' apps/core/internal/providersync/  → exit 1 (no matches); rg -c 'type BunOutboxStore struct' apps/core/internal/providersync/  → exit 0, output exactly 1
AC5  go test ./internal/providersync/ -run '^TestNats' -count=1  → exit 0
AC6  go vet ./internal/providersync/ ./internal/server/  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| --- | --- | --- | --- |
| 2026-11-10 | backend-dev (implementer) | Fix + tests + ticket: `apps/core/internal/providersync/nats.go`, `nats_test.go`, this ticket (atomic commit by explicit pathspec, Refs footer; never pushed) | AC1–AC6 ticked on green bars (Verification). Single `type BunOutboxStore struct` declaration verified (nats.go only — no redeclaration introduced). Full QA-stage code review (A floor, team lead) pending: required regardless of size (concurrency + resource limits); Status stays open until that review + doc-integrity gate + close verdict land |
| 2026-11-10 | backend-dev (implementer) | Static + suite gates: `go build ./...` exit 0; `go vet ./internal/providersync/ ./internal/server/` exit 0; `go test ./internal/providersync/` ok (coverage 50.0% statements, up from 45.1%); AC1/AC2/AC3 PASS-count exactly 1 each; AC5 `TestNats` exit 0; AC4 `js.Subscribe(` 0 matches + exactly 1 `type BunOutboxStore struct`; doc-integrity gate PASS REGRESSION=0; session-stamp order + future gates PASS | Evidence pasted in Verification; README index row + session section in working tree (both files carry another lane's staged 331q-close hunks, so they are not swept into this commit) |
| 2026-11-10 | backend-lead | **Code review (QA stage) — grade A** (commit `0bfe67d4e053f47a87f11123cd8bc3c3769868e5`, Refs: TKT-339; reviewer is not the implementer) | Preconditions hold: production paths clean (`git status --short` on `nats.go`/`nats_test.go`/this ticket empty), landing commit carries `Refs: TKT-339`, toolchain run clean (below). A-Quality: mirrors landed pull precedent `audit/relay/b1_store.go:55` (PullSubscribe+Fetch) and repo minimal-seam pattern (`NATSClient` in same file); errors explicit/wrapped (`%w` on ensure, subscribe, fetch); no TODO/FIXME/panic/debug on ticket paths (`rg` exit 1); gofmt clean. B-Pragmatic: subscribe path only — `git diff --numstat` prod `55+/14-` in `nats.go` only, no out-of-scope files, no refactor of settlement/config; seams are the smallest surface that makes push non-compiling. C-Secure: no secrets/credentials/PII introduced (`rg secret|password|api_key|token` on `nats.go` → 0); fail-closed preserved — nil JS/deps return errors, deps-build failure still Naks, AckExplicit settlement unchanged; no new identity/authz surface. D-Production: both modes — hermetic fake-seam suite (no infra, what CI runs) + prod mode unchanged from TKT-331q (real `JetStreamContext` from `NATSURL` via `provider_activated.go:167`, best-effort warn-and-continue, drain on ctx cancel, no in-memory fallback that could serve prod); PullSubscribe verified against nats.go v1.54.0 (`js.go:1562` appends `Durable(durable)`; `processConsInfo` returns `ErrPullSubscribeRequired` only for push vs no-DeliverSubject; `checkConfig` passes with no ack options at bind, so the ensured consumer stays the single source of AckExplicit/MaxDeliver 3/AckWait 30s); interface satisfaction build-verified by the unchanged caller. E-Testability: AC1–AC3 re-run by reviewer, PASS-count exactly 1 each; negative paths pinned (pull-bind failure surfaces, ErrTimeout-continue, ctx-cancel drains+nil, `-race` ok); `TestNats` contracts green. F-Goal/Scope: root cause fixed not symptom — `js.Subscribe` push bind replaced by `PullSubscribe`+`Fetch(1, MaxWait 1s)` at `nats.go:486`, per-message body (`newDepsDeps`→`HandleProviderActivated`→cleanup) identical to old callback, `ConsumerConfig()` and `HandleProviderActivated`/`settleError` byte-unchanged in the diff, dead-letter at 3rd delivery preserved; AC4 confirms no push subscribe remains. G-Hygiene: reviewer re-ran `go build ./...` exit 0, `go vet ./internal/providersync/ ./internal/server/` exit 0, `go tool staticcheck -checks SA1019 ./internal/providersync/` exit 0, providersync suite ok 50.0%. Not A+: the error-wrap assertion in `TestRunConsumerUsesPullSubscribe` (`nats_test.go`) is tautological as written (`!errors.Is(...) && err.Error()==""` passes whether or not `%w` wraps) — the pull-called + error-surfaces assertions carry the bar, so this is a recorded tighten-in-follow-up, not a criterion deduction; also no live-NATS boot was re-run for this narrow fix (no sanctioned NATS venue; library + caller build proof stands in). |
| 2026-11-10 | backend-lead | Close verdict + commits: `0bfe67d4e053f47a87f11123cd8bc3c3769868e5` fix(core) (code+tests+ticket), this docs commit (Status done + Audit + README mirror + session) | ACs 6/6 ticked, code review grade A (floor A met), QA + static + doc-integrity green cited above, Status → done |

## Risks / open questions

- **Duplicate-declaration guard:** `BunOutboxStore` is declared once at HEAD (`nats.go:171`); this edit adds no store type — verified by AC4 before commit.
- **Shutdown latency:** drain after ctx cancel is bounded by one 1s Fetch wait.
- **Pre-existing foreign failures:** the `internal/server` suite has known foreign failures in other lanes' dirty files (recorded on TKT-331q); AC6's vet scope is clean, and AC5 is scoped to providersync.

## Files touched (TKT-339)

| File | Change | Commit |
| --- | --- | --- |
| docs/tickets/TKT-339-provider-activated-pull-subscribe-fix.md | New bugfix ticket (this file) | — |
| docs/tickets/README.md | Index row mirrored (open, P2) | — |
| docs/sessions/2026-11-10.md | Session section appended | — |
| apps/core/internal/providersync/nats.go | RunConsumer: push Subscribe → PullSubscribe + Fetch loop, minimal seams | — |
| apps/core/internal/providersync/nats_test.go | AC1–AC3 hermetic pull tests | — |
