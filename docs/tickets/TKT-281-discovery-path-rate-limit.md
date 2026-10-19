<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Discovery-path rate limit — a rate-limit control on the `N→G→P→G→N` search path, charged in G against the `availability.Counter` port

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, architecture
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending); security reviewer (non-author, per ADR-018b:98): (pending)
- **Created:** 2026-10-20
- **Linked sessions:** `docs/sessions/2026-10-20.md`
- **Parent ticket:** [TKT-106](TKT-106-search-pipeline-implementation.md) (full search pipeline implementation) — the ADR-018b family this gap belongs to
- **Depends:** the **security placement sign-off** required by [ADR-018b](../adr/ADR-018b-discovery-pipeline-topology-reorder.md) Amendment 1's M3 and M8 — "its placement is a security-relevant decision that requires security review before it is built". Until that verdict is recorded in this ticket, this ticket does **not** start (see `## Prerequisites`).

## Goal

The discovery request path (`N→G→P→G→N`) carries a rate-limit control, charged in **G** against the existing `availability.Counter` port, keyed on the **verified** tenant/consumer identity — never on a request-body or client-asserted value — with [ADR-028](../adr/ADR-028-rate-limit-counter-dimensions.md)'s dimensions (L1 caller tier, L2 caller×target, a named burst window), a truthful `Retry-After` derived from `PTTL`, and a fail-closed denial (`RATE_LIMIT_UNAVAILABLE`) that never masquerades as "over limit". When this ticket is done: an over-limit search is refused **before** the embedding call is made, and the refusal is truthful about whether the counter was over limit or unavailable.

## Background / context

[ADR-018b](../adr/ADR-018b-discovery-pipeline-topology-reorder.md) (accepted 2026-10-19) reorders the v1 discovery pipeline from `N→P→G→N` to `N→G→P→G→N`. Its rate-limit sentence asserted a **preservation** — "N still rate-limits before the N→G call" — and that premise is false of the tree: there is **no rate limiter at N**, none at P, and **none on the discovery request path in any runtime**. Amendment 1 (`7bcfad65`) corrected the premise and proposed its replacement (M3):

> The discovery request path must carry a rate-limit control, and its placement is a security-relevant decision that requires security review.

The user **accepted M3 on 2026-10-20** ("accept M3"; ADR-018b M8, commit `2c285059`). The requirement is now a standing decision of the ADR; **the placement is not settled by the acceptance** — G is the architect's proposal (M5), N and the P hop remain options under security review, and [TKT-140](TKT-140-resilience-all-runtimes.md) is the N-side candidate.

**The absence is pre-existing.** The reorder removes no control, so the reorder is not blocked and this ticket is new work, not a repair. [TKT-106u](TKT-106u-authz-migration-verification.md) — the ADR-018b pre-implementation gate — recorded the gap as inventory slot **C12** (`NOT PRESENT TODAY`, with its evidence) and named this ticket as the follow-up.

Key references:
- [ADR-018b](../adr/ADR-018b-discovery-pipeline-topology-reorder.md) — accepted ADR; Amendment 1's M1 (the measurement), M3 (the accepted requirement), M4 (the family consequence), M5 (the gap, its owner, the proposed placement and ticket), M8 (the user's acceptance)
- [ADR-028](../adr/ADR-028-rate-limit-counter-dimensions.md) — the dimension grammar this ticket charges against: D2 (the port contract), D3 (the key grammar), D4 (the window identity), D5 (`Retry-After` and the fail-closed denial)
- [TKT-106u](TKT-106u-authz-migration-verification.md) — the pre-implementation gate that recorded the gap (slot C12)
- [TKT-140](TKT-140-resilience-all-runtimes.md) — the N-side candidate (Phase 2 step 5, a gateway-wide HTTP middleware)
- [module-subsystem.md](../architecture/module-subsystem.md) — line 69, the cross-runtime tenant identity rule (no runtime trusts a tenant_id it did not derive from its own auth validation)

## Scope

- In scope:
  - **The rate-limit charge on the discovery request path in `G`**, charged against the existing `availability.Counter` port (`apps/core/internal/availability/counter.go:58`) — the control ADR-018b's M3 requires and the tree does not have.
  - **The counter key**: the **verified** tenant/consumer identity G derived by its own session/tenant validation (`module-subsystem.md:69`) — never a request-body field, a client-asserted header, or a value forwarded by N.
  - **The dimensions** (ADR-028's, verbatim): L1 caller tier, L2 caller×target, a named burst window, and a truthful `Retry-After` derived from `PTTL`.
  - **The fail-closed denial path**: a counter error, a nil counter, or an unarmed reset denies as `RATE_LIMIT_UNAVAILABLE` — **never** as "over limit" — with one opaque caller-visible reason (ADR-018b:47) and the full cause logged internally.
  - **The placement sign-off's implementation consequence**: the G-side charge and its dimensions, exactly as the sign-off approves them (see `## Prerequisites`).
- Out of scope / non-goals:
  - The proto and the gRPC contract — [TKT-106t](TKT-106t-grpc-contract-reorder.md).
  - The G authz gate, the G→P embed client, the deadline value and the degraded path — [TKT-106y](TKT-106y-adr018b-g-side-reorder.md).
  - The P side — [TKT-106z](TKT-106z-adr018b-p-side-embedding-service.md).
  - The deny-path telemetry — [TKT-106v](TKT-106v-deny-path-telemetry.md).
  - The integration-test updates for the new topology — [TKT-106w](TKT-106w-integration-test-topology-update.md).
  - The doc syncs — [TKT-106x](TKT-106x-adr018b-doc-syncs.md).
  - **The N-side edge limiter** — [TKT-140](TKT-140-resilience-all-runtimes.md). The placement review may layer one in; that is the reviewer's decision, not this ticket's (see `## Risks`).

### Boundary rule (interfaces this ticket CONSUMES and where each half sits)

- `availability.Counter` / `CounterKey` / `Window` / `Sample` — **OWNED** by the availability package (ADR-028 D2, frozen by TKT-206b). This ticket **consumes** the port: it builds the key, selects the window, reads the sample. It does **not** widen the port, add a method, or change the `CounterKey` shape.
- The Valkey counter adapter — **OWNED** by `apps/core/internal/cache/counter.go` (TKT-206b). This ticket consumes the adapter as-is: it changes no key grammar, no Lua script, no client op.
- ADR-028's dimension grammar — **OWNED** by [ADR-028](../adr/ADR-028-rate-limit-counter-dimensions.md). This ticket consumes L1, L2, the burst window, the charge order and the `Retry-After` rule as specified; it does not re-open the grammar.
- The **thresholds' product grounding** — **NOT** owned by this ticket. TKT-205's L1–L5 sign-off is grounded in the availability surface's flows, not the discovery path's (see `## Risks`).
- The deny-path counter and telemetry — **OWNED** by [TKT-106v](TKT-106v-deny-path-telemetry.md); this ticket adds no deny telemetry.
- The gateway's HTTP middleware — **OWNED** by [TKT-140](TKT-140-resilience-all-runtimes.md); this ticket does not build it.
- The authz gate and the G→P embed client — **OWNED** by [TKT-106y](TKT-106y-adr018b-g-side-reorder.md); this ticket charges before the embed hop and does not decide authorization.

## Implementation details

- **The port is frozen and is consumed as-is.** `availability.Counter` (`apps/core/internal/availability/counter.go:58`) is `Incr(ctx context.Context, key CounterKey, window Window) (Sample, error)` plus `Close() error`. `CounterKey` (`counter.go:72`) carries `Tenant`, `Subject`, `Target` — **semantics only, never key material**; the adapter owns hashing and segmentation. A non-empty `Target` selects the caller×target (L2) bucket; an empty `Target` selects the caller-tier bucket. `Window` (`counter.go:88`) is `{Name, TTL}`: `Name == ""` is the sustained window (the `:w:` segment is omitted entirely), a non-empty `Name` is a segment-safe token — the burst window. The window name is **part of the key**, so two windows over one `CounterKey` are two buckets, which is what makes the 10s burst tier expressible through a single method. `Sample` carries `Count` and `ResetIn`; `ResetIn <= 0` means no TTL was armed.
- **The charge on this path is NEW — the availability limiter is not on it.** The composed discovery pipeline's Stage 5 is `schedule.Engine.Filter` (`apps/core/internal/pipeline/orchestrator.go:277`) — **not** `availability.QueryService`. `availability.CallerLimiter` is applied by `availability.QueryService.Query` (`apps/core/internal/availability/query.go:372`) on `/api/v1/availability/*`; neither G discovery entrypoint (`apps/core/internal/server/semantic_retrieval_grpc.go:87`, `apps/core/internal/server/pipeline_wiring.go:82`) charges a counter. The charge this ticket adds is therefore a new charge on a path that carries none today — it is not a relocation of the availability limiter, and it does not touch that limiter.
- **The key is the VERIFIED identity.** The counter key is built from the tenant and subject G derived by its **own** session/tenant validation (`module-subsystem.md:69`; the claims it consumes at `apps/core/internal/authz/claims.go:229`, the tenant context it reads at `apps/core/internal/authz/context.go:74`) — never from a request-body field, a client-asserted header, or a value forwarded by N (N's own bearer handling is "TRANSCRIPTION, NOT VERIFICATION" — `apps/gateway/src/tenant-journey/jwt-hook.ts:91`). `CounterKey.Tenant` and `.Subject` are both required; the adapter rejects an empty one. `Target` is the L2 discriminator and is validated by the adapter's own charset rule.
- **The dimensions are ADR-028's, verbatim.** L1 caller tier, always, first; L2 caller×target after target resolution; the named burst window (`Window{Name: "burst"}`) as a second `Incr` over the same key. The key grammar, the window names, the TTLs and the charge ORDER are ADR-028's (D3, D4, D8) — not this ticket's to re-decide, and the same-key/shorter-TTL workaround is forbidden (ADR-028 D4).
- **`Retry-After` is truthful.** On an over-limit denial, `Retry-After = max(1, ceil(ResetIn))`, with `ResetIn` read from `PTTL` **inside the same Lua script** as `INCR` — no extra round trip, no second command, no new method (ADR-028 D5).
- **The unavailable counter fails CLOSED, and says so.** A counter error, a nil counter, or an unarmed reset (`ResetIn == 0`) denies as `RATE_LIMIT_UNAVAILABLE` — **never** as "over limit" (ADR-028 D5). The `DisabledCounter` (`apps/core/internal/cache/counter.go:86-99`) is the explicit fail-closed shape: every `Incr` returns an error, which pins the nil-Counter contract ("nil → error, hence deny downstream") as a testable value. The caller-visible reason stays **one opaque reason** across every denial cause (ADR-018b:47 — the generic-reason rule); the internal log carries the full cause, and the "no cause" (unavailable) case is distinguishable from over-limit **internally** and indistinguishable to the caller.
- **The charge lands BEFORE the embedding call.** The charge is placed in the composed `Search` handler (`apps/core/internal/server/pipeline_wiring.go:82`) **before** the G→P `EmbedQuery` hop, so an over-limit request never pays the embedding round-trip — the cost ADR-018b's authz-gate rationale is about. The ordering is load-bearing and is AC1's bar.
- **The availability surface's limiter is untouched.** `availability.CallerLimiter` and its dimensions stay exactly as they are; this ticket adds a charge on the discovery path and changes no availability behaviour.

## Prerequisites

- **WHAT:** the security **placement sign-off** required by ADR-018b Amendment 1's M3 and M8 — "its placement is a security-relevant decision that requires security review before it is built".
- **HOW:** a dated verdict from the `security` reviewer, recorded in this ticket's `## Audit` and mirrored as a decision-log row, stating the placement it approves (G only, or G plus an N-side layer) and the dimensions it accepts.
- **WHO:** `security`, with `backend-lead` (ADR-018b:98; the M3 text).
- **STOP LINE:** until the sign-off is recorded, this ticket does **not** start — record the blocker and stop. A sign-off that approves an N-side layer does not start this ticket's G-side work either: it re-scopes this ticket, and the re-scope is recorded as a dated decision row.

## Plan

1. Get the security placement sign-off recorded (this ticket's `## Prerequisites`) — nothing below starts before it.
2. Build the counter key and the window selection for the discovery path, against the frozen `availability.Counter` port: L1 caller tier, then L2 caller×target, then the named burst window; the key is the verified tenant/subject.
3. Place the charge in the composed `Search` handler **before** the G→P embed hop; wire the over-limit denial (`RATE_LIMITED` plus the truthful `Retry-After`).
4. Implement the fail-closed path: counter error, nil counter, or unarmed reset → `RATE_LIMIT_UNAVAILABLE`; the caller-visible reason stays generic, the internal log carries the cause.
5. Tests: the charge-before-embed ordering, the dimensions (L2 caller×target, the named burst window, the truthful `Retry-After`), and the fail-closed denial.
6. QA gate (owner: testing + QA agents): run the scoped suite with coverage (`go test ./apps/core/... -coverprofile=coverage.out`, `go tool cover -func=coverage.out` — the 60% floor applies to `internal/` packages) and static analysis (`go vet ./apps/core/...`); record the results in `## Audit`.
7. Doc-integrity gate (owner: devops-qa — the FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet` → exit 0 with `REGRESSION=0`; record the result in `## Audit` immediately above the close-verdict row.
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-20 | **PRIORITY P3 (M5's P4 is superseded at its line).** The band follows the decision, not the reverse. | The architect's M5 ruled the band **P4** on the ground that "P3 presumes the repo 'has decided (accepted ADR, user directive, ratified product number) and this ticket builds it'" while M3 was then **proposed, not accepted** — so P3's presumption failed and M5 fell back to P4. **The user's acceptance of M3 on 2026-10-20 (ADR-018b M8, commit `2c285059`) satisfies exactly that condition**, so the band is **P3** — "Enabling work on an accepted decision" (`docs/tickets/README.md:40`). P4's own predicate never became true: P4 is "a ruled control … that exists and is unenforced", and **no control exists** — it was the *requirement* that was undecided, and only that. The band is a consequence of the decision, not a cause of it. | Keeping P4 (rejected: P4's predicate is false — there is no control to harden, only a decided requirement to build); filing at P3 before the acceptance (rejected: the condition P3 names was unmet, which is precisely the ground the architect recorded); P0/P1 (rejected: no breach, no wrong answer to a real caller — the absence is pre-existing and the reorder removes no control). |
| 2026-10-20 | **The requirement is ACCEPTED and this ticket is CUT — and the placement is explicitly NOT settled by the acceptance.** The cut id is **`TKT-281`**, the ADR-018b M5 alternative; the ADR's proposed id `TKT-106aa` is a **two-character subticket id**, which the repo's ticket-file filter does not accept (see the reasoning cell). | The user accepted M3 on 2026-10-20 ("accept M3"; ADR-018b M8, `2c285059`): the discovery request path **must** carry a rate-limit control, and its placement is a security-relevant decision requiring security review **before it is built**. M5's conditional ("if the user declines M3, this ticket is void and must not be cut") is discharged, so the gap ticket is cut here. M5's Id row offered two ids — the family child `TKT-106aa` and "a top-level id (e.g. `TKT-281`) … the Supervisor decides, not this lane" — and the top-level id is the one the repo's tooling accepts: `scripts/gate-doc-integrity.mjs`'s ticket-file filter is `^TKT-(\d+[a-z]?)-.+\.md$` (one optional letter), and its own source comment reads "Two-character subtickets do not exist in this corpus and are not silently accepted as one". A file named `TKT-106aa-*.md` is therefore not parsed as a ticket at all: it escapes every lifecycle check (status vocabulary, responsible agent, acceptance-criteria section, decision log, priority, Audit), its index row is not machine-linked, and the file itself raises a new REGRESSION finding in the repo's FINAL gate. The ADR's proposed id is recorded here, in TKT-106u's decision log and in the inventory artefact, so every "TKT-106aa" reference still resolves to this cut. | Cutting it as `TKT-106aa` (rejected: it is the ADR's proposal, but the repo's own tooling does not accept a two-character subticket id — the ticket's own FINAL gate would be broken by the ticket's own file name, the same defect class TKT-106u's artefact rename fixed); cutting nothing and recording the gap only (rejected: the requirement is decided, and an unbuilt decided requirement leaves the discovery path uncontrolled); cutting it at P4 (rejected: the band follows the decision — see the row above). |
| 2026-10-20 | **The placement is the security reviewer's to rule, and the ticket does not start until that verdict is recorded.** | ADR-018b M3's own closing sentence — "Any decision to place, move or remove that control — at N, at G, or on the P hop — is security-relevant and requires security review before it is built" — was **part of what the user accepted**, so a placement this ticket picks is not the ticket's to pick. G is the architect's **proposal** (M5: the `Counter` port, the Valkey adapter and ADR-028's grammar already live in G, and the identity a counter needs is independently verified there per `module-subsystem.md:69`), and the two-layer shape (an edge layer at N plus an enforcement layer at G) is one of the shapes the reviewer may return. The `## Prerequisites` STOP LINE makes the dependency a stop line rather than a preference. | Ruling the placement inside this ticket (rejected: the accepted text puts it under security review, and the reviewer is a non-author — ADR-018b:98); starting the G-side work while the review is open (rejected: the requirement's own condition is "before it is built"); folding the N-side gateway middleware into this ticket (rejected: it is [TKT-140](TKT-140-resilience-all-runtimes.md)'s scope, a separate ticket, and the reviewer may layer it in or not). |
| 2026-10-20 | **AC5 carries a non-vacuity condition and an "untouched" suite bar, because the bare `rg` probe is already green today.** | The `rg -n "CounterKey\|availability.Counter" apps/core/internal/server/` probe is **green before this ticket's work**: the server package's `availability.Counter` references belong to the **enrollment intake** limiter (`apps/core/internal/server/anonymous_intake_limiter.go:57`, `:77`) and its wiring (`apps/core/internal/server/enrollment_wiring.go:221`) — not to the discovery path. A bar that is green before the work is a vacuous green, which is the defect class the family method exists to remove (a `go test -run <Name>` exits 0 when the regex matches nothing). AC5 therefore follows AC1–AC3's shape: a Condition 1 that asserts the discovery-path charge does not exist yet (RED today), then the probe, then — for the "untouched" half — the availability surface's own suite, which is the only bar that can actually catch a change to the availability limiter's behaviour. | The bare probe alone (rejected: it is green today, so it proves nothing about the discovery path); pinning the charge to a named file (rejected: the implementer may legitimately place the charge in a new server-package file, and a file-pinned bar would force a ticket edit rather than a design choice); dropping the "untouched" half of the AC (rejected: "the availability surface's existing limiter is untouched" is half the AC, and a symbol-presence grep cannot prove behaviour). |

## Acceptance criteria

- [ ] AC1: The discovery path charges the limiter, and the charge happens **before** the embedding call. **Condition 1 (the test does not exist yet):** `rg -c "func TestDiscoveryPathRateLimitChargedBeforeEmbed" apps/core/internal/server/ --glob '*_test.go'` → exit 1 (a `go test -run <Name>` exits 0 when the regex matches nothing, so the absent-test case is RED, not silently green). **Condition 2 (behaviour):** `cd apps/core && go test ./internal/server/ -run TestDiscoveryPathRateLimitChargedBeforeEmbed -count=1` → exit 0, with the output showing an over-limit request returning `RATE_LIMITED` and the embed client invoked **0** times. Both conditions evidenced separately.
- [ ] AC2: The dimensions are ADR-028's. **Condition 1 (the test does not exist yet):** `rg -c "func TestDiscoveryRateLimitDimensions" apps/core/internal/availability/ --glob '*_test.go'` → exit 1. **Condition 2 (behaviour):** `cd apps/core && go test ./internal/availability/ -run TestDiscoveryRateLimitDimensions -count=1` → exit 0, with the output showing L2 caller×target, a named burst window, and a truthful `Retry-After` derived from the existing `Counter` port. Both conditions evidenced separately.
- [ ] AC3: The unavailable-counter path fails closed, and says so. **Condition 1 (the test does not exist yet):** `rg -c "func TestDiscoveryRateLimitUnavailableFailsClosed" apps/core/internal/availability/ --glob '*_test.go'` → exit 1. **Condition 2 (behaviour):** `cd apps/core && go test ./internal/availability/ -run TestDiscoveryRateLimitUnavailableFailsClosed -count=1` → exit 0, with the output showing a counter error or an unarmed reset denying as `RATE_LIMIT_UNAVAILABLE` — **never** as over-limit — and a caller-visible reason that does not distinguish the denial cause (the internal log carries the full cause; the caller sees one opaque reason, per ADR-018b's generic-reason rule). Both conditions evidenced separately.
- [ ] AC4: The placement sign-off is recorded. Pass bar: `grep -nE "^\| 2026-10-[0-9]{2} \| security \|" docs/tickets/TKT-281-discovery-path-rate-limit.md` → exit 0 (a dated decision-log row authored by the `security` reviewer); `grep -n "placement" docs/tickets/TKT-281-discovery-path-rate-limit.md` → exit 0 (the row names the placement it approves).
- [ ] AC5: The limiter is charged on the discovery path only, and the availability surface's existing limiter is untouched. **Condition 1 (the discovery-path charge does not exist yet — the non-vacuity probe):** `rg -c "func TestDiscoveryPathRateLimitChargedBeforeEmbed" apps/core/internal/server/ --glob '*_test.go'` → exit 1 today (the absent-test case is RED — the server package's `availability.Counter` references that exist today belong to the **enrollment intake** limiter and its wiring, NOT to the discovery path, so the `rg` probe in Condition 2 is already green before this ticket's work and cannot carry this AC on its own). **Condition 2 (the server package charges the port itself):** `rg -n "CounterKey|availability.Counter" apps/core/internal/server/ --glob '!**/pb/**'` → exit 0. **Condition 3 (the availability surface is untouched):** `rg -n "CallerLimiter" apps/core/internal/availability/query.go` → exit 0 (the availability surface's existing limiter is unchanged); `cd apps/core && go test ./internal/availability/ -count=1` → exit 0 (the availability surface's own suite, limiter tests included, is still green).

## Verification

Commands run and their evidence (the implementer pastes its own outputs at close):

```
<command 1>  → <exit 0 + summary>
```

### Cut-time bar runs — 2026-10-20 (the bars are proven RUNNABLE; a red bar here is red because the work has not been done)

```
AC1  rg -c "func TestDiscoveryPathRateLimitChargedBeforeEmbed" apps/core/internal/server/ --glob '*_test.go' → exit 1 (no match — RED BY DESIGN: the test does not exist yet)
AC1  cd apps/core && go test ./internal/server/ -run TestDiscoveryPathRateLimitChargedBeforeEmbed -count=1 → exit 0 (no test matched — the vacuous-green shape AC1's Condition 1 exists to catch)
AC2  rg -c "func TestDiscoveryRateLimitDimensions" apps/core/internal/availability/ --glob '*_test.go' → exit 1 (no match — RED BY DESIGN)
AC2  cd apps/core && go test ./internal/availability/ -run TestDiscoveryRateLimitDimensions -count=1 → exit 0 (no test matched)
AC3  rg -c "func TestDiscoveryRateLimitUnavailableFailsClosed" apps/core/internal/availability/ --glob '*_test.go' → exit 1 (no match — RED BY DESIGN)
AC3  cd apps/core && go test ./internal/availability/ -run TestDiscoveryRateLimitUnavailableFailsClosed -count=1 → exit 0 (no test matched)
AC4  grep -nE "^\| 2026-10-[0-9]{2} \| security \|" docs/tickets/TKT-281-discovery-path-rate-limit.md → exit 1 — RED BY DESIGN: the security review has not happened yet (AC4 is the implementer's close bar)
AC4  grep -n "placement" docs/tickets/TKT-281-discovery-path-rate-limit.md → exit 0
AC5  rg -c "func TestDiscoveryPathRateLimitChargedBeforeEmbed" apps/core/internal/server/ --glob '*_test.go' → exit 1 (no match — RED BY DESIGN: the discovery-path charge does not exist yet)
AC5  rg -n "CallerLimiter" apps/core/internal/availability/query.go → exit 0
AC5  rg -n "CounterKey|availability.Counter" apps/core/internal/server/ --glob '!**/pb/**' → exit 0 (GREEN TODAY — the server package's `availability.Counter` references belong to the enrollment intake limiter, NOT to the discovery path; that is why AC5's Condition 1 exists)
AC5  cd apps/core && go test ./internal/availability/ -count=1 → exit 0 (ok, github.com/csprng/core/internal/availability)
```

## Files touched (TKT-281)

One row per file, with the commit that introduced it. The section is append-only: a superseding row is added, never a rewrite. The cut commit's SHA is filled in by a follow-up appended row once it lands.

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-281-discovery-path-rate-limit.md` | The cut — this ticket, the ADR-018b discovery-path rate-limit gap | `pending` |
| `docs/tickets/TKT-281-discovery-path-rate-limit.md` | **SUPERSEDES the cut row above** (append-only: that row is left standing as the record of the cut, not edited). The cut landed — the ticket is filed at `draft` / P3, and the security placement sign-off is its `## Prerequisites` STOP LINE | `1ed56c88e83ee4c6a9aa0358fc95dc226d0fb267` |
| `docs/tickets/README.md` | The index row for this ticket — the `TKT-281` row, staged alone (another lane's uncommitted `TKT-279` index row was left in the working tree, not absorbed) | `1ed56c88e83ee4c6a9aa0358fc95dc226d0fb267` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-20 | project-manager (cutter) | The cut — the ADR-018b M3 acceptance landed as a ticket (ADR-018b M8, commit `2c285059`) | The gap ticket is cut at **P3** with the security placement sign-off as its `## Prerequisites` STOP LINE. **No code was written and no test suite was run for this slice** — this is a `draft` ticket, and its AC bars are RED BY DESIGN until the implementer writes the tests. The cut's own gates (doc-integrity, decision-log table, ticket uniqueness, scope clarity, audit placeholder, touched requirement, session stamp order/future) are recorded in the cutter's report. |

## Risks / open questions

- **The fail-closed blast radius is the whole discovery read path.** `DisabledCounter` fails closed and ADR-028 rules `RATE_LIMIT_UNAVAILABLE` as a denial, so a Valkey outage would deny **every** discovery search — and the discovery path is the app's core read path. The placement review must decide whether that coupling is acceptable as-is, or whether a local in-memory fallback is required. This is the reviewer's question, not this ticket's to pre-empt.
- **The thresholds are NOT TKT-205's L1–L5.** TKT-205's sign-off is grounded in the availability surface's flows — "comparison-view grounding holds (about 5 providers briskly per TKT-147:91-93)" and "no measured picker-prefetch fan-out exists in TKT-155b" — and its L5 was withdrawn (ADR-028 D9). The discovery path's own dimension values therefore need their own **product grounding**; this ticket charges ADR-028's grammar, and the values it charges are the reviewer's/product's call, not this ticket's invention.
- **The N-side layer is a SEPARATE ticket and the two must not double-charge the same budget.** [TKT-140](TKT-140-resilience-all-runtimes.md)'s Phase 2 step 5 is a **gateway-wide** HTTP middleware, so it would cover the discovery path **by construction** — it is a discovery-path control under M3 and the N-side candidate for the placement review. If the review approves a two-layer shape, the perimeters must be stated so the edge layer and the G layer never charge the same budget against shared state (the TKT-277b precedent: independent perimeters, never shared state).
- **The placement review may re-scope this ticket.** If the sign-off approves an N-side layer, it does not start this ticket's G-side work either: the re-scope is recorded as a dated decision row, and the ACs are re-pointed there.
- Workspace is dirty with other lanes' work; stage only owned files — path-scoped `git add -- <paths>` with every path named explicitly. Never `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore`, or `git reset --hard`.
