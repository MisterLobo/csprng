<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Gateway gRPC deadline propagation, then breaker

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, architecture
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`
- **Parent ticket:** [TKT-321](TKT-321-breakers-backoffs-retries-parent.md)
- **Related:** [TKT-292](TKT-292-g-p-embed-hop-degradation.md) (the G→P parent — its embed leg is owned there; this child coordinates and does not duplicate it), [TKT-292b](TKT-292b-g-side-embed-hop-observability-and-budget.md) (G-side observability — this child does not touch its log classification)

## Goal

The gateway propagates caller deadlines through its gRPC client options and carries a breaker on the §2 thresholds, so a slow core dependency is shed with `circuit_open` instead of consuming gateway capacity — sequenced deadline-first, breaker-second, without touching the TKT-292 embed leg.

## Background / context

Anchors: `apps/gateway/src/grpc/grpc-options.ts:65-85` (client options, no deadline propagation) and `apps/gateway/src/availability/availability.module.ts:29-46` (availability client wiring). §2 decides the gateway→core breaker (sony/gobreaker + Fiber middleware, 5/10s, 30s) and the gRPC retry policy (3 attempts, 100ms initial). TKT-292 already owns the G→P embed hop's deadline/admission on the P side (292a) and G-side observability (292b).

## Scope

- In scope:
  - Deadline propagation in `apps/gateway/src/grpc/grpc-options.ts` (caller deadline → per-call gRPC deadline).
  - A breaker on the gateway→core gRPC client with §2 thresholds, returning the §2 `circuit_open` shape (`{"code":"circuit_open","retryAfter":30}`) at the Fiber/HTTP face.
  - Named consumers of the transport + `gateway-core` breaker (discovery amendment 2026-11-06; no scope expansion — these consumers already use `gatewayGrpcClientOptions`): (1) discovery — `DiscoveryController.ranked` → `SearchGrpcBackend.search` (`apps/gateway/src/discovery/backends.ts:156-169`, wired via `gatewayGrpcClientOptions` in `discovery.module.ts:31-38`); (2) provider-read — `provider.module.ts:36` via `gatewayGrpcClientOptions`, call site `provider.service.ts` (`GetPublicProviderProfile`); (3) tenant-journey (the brief's 'provider-journey' — the tree name is tenant-journey) — `tenant-journey.module.ts:37` via `gatewayGrpcClientOptions`. The discovery consumer is pinned by AC6 below.
  - Tests: deadline propagates to the downstream call; open breaker fast-fails with `circuit_open`.
- Out of scope / non-goals:
  - The TKT-292 embed leg — [TKT-292](TKT-292-g-p-embed-hop-degradation.md), [TKT-292a](TKT-292a-p-side-embed-hop-deadline-and-admission.md), [TKT-292b](TKT-292b-g-side-embed-hop-observability-and-budget.md) own it; this child coordinates, never duplicates.
  - The G→P embed budget value (250ms/500ms ceiling) — owned by TKT-292b; this child propagates whatever budget is set, never sets it.
  - Gateway HTTP retry on the web face — Web retry:0 is intentional (family non-goal).

## Implementation details

- **Sequencing is the design:** deadline propagation first (so the breaker measures real downstream latency, not queued gateway time), breaker second. Boundary: this ticket owns `grpc-options.ts` and the availability module wiring; TKT-292b owns the embed budget value and its log classification — the two meet at the per-call deadline, and neither hardcodes the other's value.
- **Breaker config:** name `gateway-core`; 5 failures/10s, reset 30s (§2). gRPC retry: 3 attempts, exponential + jitter, 100ms initial, per-method policy in proto (§2) — this child wires the client-side options, it does not rewrite proto policies.

## Plan

1. Implement deadline propagation in `grpc-options.ts:65-85` (derive per-call deadline from the caller context).
2. Wire the availability module client (`availability.module.ts:29-46`) through the deadline-propagating options.
3. Add the gateway→core breaker with §2 thresholds and the `circuit_open` HTTP-face shape.
4. Tests: deadline propagation; open-breaker fast-fail.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Deadline first, breaker second — in that order, in one ticket. | A breaker installed before deadline propagation trips on gateway queueing time rather than downstream latency, so it measures the wrong signal. Propagation fixes the measurement; the breaker then acts on a true signal. | Breaker first (REJECTED: measures queueing, not downstream health); two separate tickets (REJECTED: the second ticket's measurement depends on the first's landing, and the order would be re-litigated). |
| 2026-11-06 | The embed budget value is not set here. | TKT-292b owns the 250ms/500ms budget and its configurability; this child propagates whatever is set. Two owners for one number is how the number drifts. | Setting the budget here (REJECTED: duplicates 292b and splits the contract). |
| 2026-11-06 | Service-to-service survey extension (deleg_6500e01b) registered; scope boundary with 321f corrected. | A follow-up architect survey mapped every sync hop beyond the Core channel. Boundary, now stated in both tickets: 321c keeps the shared-transport half (caller deadline → per-call gRPC deadline in `grpc-options.ts:86-105`, and the `gateway-core` breaker); TKT-321f takes the call-site half (missing timeouts in the availability/booking controllers, Gateway→Signal + OpaqueAuth deadline/admission, the Gateway→AI→Signal double-proxy budget, the Core→AI bulkhead remainder, and the dead AuditService fix-or-remove). This ticket's scope text and ACs are unchanged — the survey added a sibling, not new work for this lane. | Folding the survey findings into 321c (REJECTED: the surface spans Signal, AI, ops, and Core, too broad for one close bar); leaving 321c unamended (REJECTED: the boundary would live in only one of the two tickets that share it). |
| 2026-11-06 | Citation corrections verified at cut time. | The survey's anchors were approximate: `signal-proxy.service.ts` is under `apps/gateway/src/grpc/` (not `provider/`), `PROXY_DEADLINE_MS` at `:29` with calls at `:71,83,95`; `auth/backends.ts:54` is the deadline constant (timeouts at `:432`+); `tenant-journey/backends.ts:174` is a `DEADLINE_EXCEEDED` mapping line (timeouts at `:367`+); `server.go:1513-1523` is the Temporal dial, not `ExecuteWorkflow` (`booking_grpc.go:162`). 321c's own anchor is also corrected here: `gatewayGrpcClientOptions` sits at `grpc-options.ts:86-105`, not `:65-85` (that range is the proto-path/server-options helpers). The corrected lines are used in 321f; nothing in this ticket depends on the old numbers. | Copying the survey lines verbatim (REJECTED: phantom citations misdirect the implementer). |
| 2026-11-06 | **Discovery amendment (deleg_8bf9ceac): named consumers pinned — discovery (`SearchGrpcBackend.search`), provider-read, tenant-journey; new verification AC6. No scope expansion.** Verified against the tree: `SearchGrpcBackend.search` (`backends.ts:156-169`) carries only an rxjs `timeout` (`SEARCH_FORWARD_DEADLINE_MS = 5000` at `:46`) and no gRPC deadline, maps `UNAVAILABLE`/`DEADLINE_EXCEEDED` to 503 and everything else to 502 (`backends.ts:326-338`), and its client is built via `gatewayGrpcClientOptions` (`discovery.module.ts:31-38`) — so the 321c transport reaches it without any new wiring. Provider-read (`provider.module.ts:36`) and tenant-journey (`tenant-journey.module.ts:37`) also build their clients via `gatewayGrpcClientOptions`. | Naming the consumers makes the boundary checkable: an implementer must show the deadline landing on the search call specifically (AC6), not merely somewhere in `grpc-options.ts`. The brief's \"provider-journey\" is corrected to the tree's tenant-journey module name. No new call site is added — discovery, provider-read and tenant-journey already consume this transport, so pinning them expands scope by zero. | A separate discovery ticket (REJECTED: the consumer already exists on this transport; a second close bar for no new wiring is bureaucracy); leaving consumers unnamed (REJECTED: the deadline could land transport-wide while the discovery search call never carries it). |

## Acceptance criteria

- [ ] AC1: **Deadline propagation exists in grpc-options.** Pass bar: `rg -n "deadline|Deadline" apps/gateway/src/grpc/grpc-options.ts` → exit 0, and the derived value is passed to the call (operator shows the call site).
- [ ] AC2: **Breaker with §2 thresholds and `circuit_open` shape.** Pass bar: `rg -n "circuit_open" apps/gateway/src/` → exit 0, and a test asserts an open breaker returns `{"code":"circuit_open","retryAfter":30}` at the HTTP face.
- [ ] AC3: **Behaviour tests green.** Pass bar: `npx jest src/grpc src/availability` (scoped) → exit 0 from `apps/gateway`.
- [ ] AC4: **No TKT-292 embed-leg files touched.** Pass bar: `git diff --name-only` against the landing base contains no path under the TKT-292-owned embed files (`apps/ai/src/embedding_service.py`, `apps/ai/src/grpc_server.py`).
- [ ] AC5: **Toolchain clean.** Pass bar: `npx tsc --noEmit` from `apps/gateway` → exit 0.
- [ ] AC6: **The discovery consumer (`SearchGrpcBackend.search`) carries the propagated deadline.** Pass bar: `rg -n "search" apps/gateway/src/discovery/discovery.module.ts` → exit 0 showing the client built via `gatewayGrpcClientOptions`, and `npx jest src/discovery` (scoped) → exit 0 from `apps/gateway`, with a test asserting the per-call gRPC deadline reaches `SearchGrpcBackend.search` (`backends.ts:156-169`) — i.e. a slow Core `Search` fails with `DEADLINE_EXCEEDED` before the rxjs `timeout({ each: ctx.deadlineMs })` alone would fire.

## Verification

```
<command 1>  → <exit 0 + summary>
```

## Files touched (TKT-321c)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-321c-gateway-grpc-deadline-breaker.md` | The cut — Gateway gRPC deadline propagation, then breaker | `pending` |
| `docs/tickets/TKT-321c-gateway-grpc-deadline-breaker.md` | Discovery amendment 2026-11-06 (Refs: TKT-321, deleg_8bf9ceac): named consumers pinned (discovery, provider-read, tenant-journey); AC6 pins `SearchGrpcBackend.search`; Decision-log row appended | `pending` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-06 | project-manager (cutter) | The cut — Gateway gRPC deadline propagation, then breaker | **No code was written and no test suite was run** — a `draft` ticket whose AC bars are RED BY DESIGN until implemented. |
| 2026-11-06 | project-manager (discovery-amendment lane) | 321c discovery amendment — named consumers pinned, AC6 for `SearchGrpcBackend.search` (ticket amendment only, no code) | No implementation attempted; Scope + Decision log updated, AC6 added; gates run read-only, exit codes in session log `docs/sessions/2026-11-06.md`. |

## Risks / open questions

- **Per-method proto retry policies** are out of scope for the wiring; if a method lacks a policy, that is recorded as a follow-up, not fixed by editing proto in this lane.
