<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Service-to-service deadlines, missing timeouts, and dead-edge removal

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, architecture, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`
- **Parent ticket:** [TKT-321](TKT-321-breakers-backoffs-retries-parent.md)
- **Related:** [TKT-321c](TKT-321c-gateway-grpc-deadline-breaker.md) (the Core-channel deadline+breaker half — this ticket does not duplicate it), [TKT-292](TKT-292-g-p-embed-hop-degradation.md) (the G→P embed parent — the bulkhead remainder here coordinates with it), [TKT-292a](TKT-292a-p-side-embed-hop-deadline-and-admission.md) (P-side admission), [TKT-292b](TKT-292b-g-side-embed-hop-observability-and-budget.md) (G-side budget/observability), [TKT-321d](TKT-321d-temporal-breaker-on-retry.md) (Temporal breaker — the Core→Temporal non-goal here defers to it)

## Goal

Every gateway service-to-service hop that is not already owned by [TKT-321c](TKT-321c-gateway-grpc-deadline-breaker.md) carries a real gRPC deadline (not only an rxjs timeout), the bare `firstValueFrom` call sites that have no timeout at all gain one, the Gateway→Signal and OpaqueAuth hops gain breaker/admission on the §2 thresholds, the Gateway→AI→Signal double proxy stops stacking two fresh 5s budgets, the Core→AI embedding bulkhead remainder lands, and the dead Gateway AuditService edge is either served or removed — with the Temporal, NATS, and dead-proto edges recorded as explicit non-goals.

## Background / context

An architect service-to-service survey (delegation `deleg_6500e01b`) mapped every sync hop between runtimes; each citation below was re-verified against the tree at cut time (2026-11-06) and corrected where the survey line was approximate (see Decision log). The pattern that recurs is the TKT-292 one: an rxjs `timeout({ each: 5000 })` (e.g. `apps/gateway/src/auth/backends.ts:432`, `apps/gateway/src/discovery/backends.ts:164`, `apps/gateway/src/provider/provider.service.ts:71`, `apps/gateway/src/grpc/signal-proxy.service.ts:71`) abandons the gateway-side await but sets no gRPC deadline, so Core/Signal keep working after the gateway has given up. The shared transport (`apps/gateway/src/grpc/grpc-options.ts:86-105`, `gatewayGrpcClientOptions`) sets no deadline and no keepalive, and no proto carries a retry policy. Three call sites have no timeout operator at all: `apps/gateway/src/availability/availability.controller.ts:65` and `apps/gateway/src/booking/booking.controller.ts:172,208,346,401,449,480,529` (bare `firstValueFrom`). The Gateway→Signal hop (`apps/gateway/src/grpc/signal-proxy.service.ts:63-100`, server `apps/signal/src/grpc.rs:31-104`) and the OpaqueAuth hop (`apps/gateway/src/auth/backends.ts:396-545`, server `apps/signal/src/grpc.rs:121-126`) share the rxjs-only shape; OpaqueAuth explicitly has no retry (`apps/gateway/src/auth/auth.service.ts:36,191` — correct, preserved here). The AI Python proxy (`apps/ai/src/signal_proxy.py:19-80`) already passes a real `timeout=PROXY_DEADLINE_SECONDS` (5.0s) into grpcio stubs, so Gateway→AI→Signal stacks two fresh 5s budgets. Core→AI embedding (`apps/core/internal/server/embedding_client.go:50`, `apps/core/internal/server/pipeline_wiring.go:320,325,415-430`) is covered by [TKT-292](TKT-292-g-p-embed-hop-degradation.md)/[TKT-292a](TKT-292a-p-side-embed-hop-deadline-and-admission.md)/[TKT-292b](TKT-292b-g-side-embed-hop-observability-and-budget.md) plus [TKT-321c](TKT-321c-gateway-grpc-deadline-breaker.md) except its bulkhead/admission remainder and the `httpx.Timeout(30s)` at `apps/ai/src/embedding_service.py:657` (config default `request_timeout_seconds = 30.0` at `:304`) versus the 250ms Core budget (`pipeline_wiring.go:320,325`). The ops C# proxy (`apps/ops/SignalProxy.cs:37-72`, `apps/ops/Config.cs:31` 5s) already uses a real `CallOptions` deadline — the correct pattern the gateway lacks. The dead edge: the gateway AuditService client (`apps/gateway/src/audit/backends.ts:123-163`, `apps/gateway/src/audit/audit.module.ts:27`) has no Core server registration — `RegisterAuditServiceServer` appears only in the generated `apps/core/internal/grpc/pb/csprng/audit/v1/audit_grpc.pb.go:136`, never in `apps/core/internal/server/server.go`.

## Scope

- In scope:
  - Missing timeouts: add a timeout operator (and, via [TKT-321c](TKT-321c-gateway-grpc-deadline-breaker.md)'s transport, a real deadline) to every bare `firstValueFrom` in `apps/gateway/src/availability/availability.controller.ts` and `apps/gateway/src/booking/booking.controller.ts`.
  - Gateway→Signal (`Signal.Enrich`/`Query`/`HealthCheck`): convert the rxjs-only timeout in `apps/gateway/src/grpc/signal-proxy.service.ts` to a real per-call gRPC deadline and add a breaker (name `gateway-signal`, §2 thresholds: 5 failures/10s, 30s reset) with the §2 `circuit_open` shape at the gateway face.
  - Gateway→Signal OpaqueAuthService (`apps/gateway/src/auth/backends.ts` `SignalOpaqueGrpcBackend`): real per-call gRPC deadline plus an admission limit (bounded concurrency); retry stays absent — the explicit no-retry in `apps/gateway/src/auth/auth.service.ts:36,191` is correct and preserved.
  - Double proxy: Gateway→AI→Signal must spend one end-to-end budget — the AI hop (`apps/ai/src/signal_proxy.py`) propagates the remaining inbound deadline instead of resetting a fresh 5s.
  - Ops C#→Signal parity: add the same breaker/admission as the gateway→Signal hop to `apps/ops/SignalProxy.cs`; its existing `CallOptions` deadline (`Config.cs:31`) is not changed.
  - Core→AI embedding bulkhead remainder only: a concurrency cap on the Core→AI `EmbedQuery` call path and inbound-deadline propagation into the httpx client (`apps/ai/src/embedding_service.py:654-667`, `httpx.Timeout` at `:657`), so the 30s httpx timeout cannot outlive the 250ms Core budget. This tickets only the remainder — see the boundary below.
  - Dead AuditService edge, fix-or-remove: EITHER register the AuditService server in Core (`apps/core/internal/server/server.go`) OR remove the gateway AuditService client (`apps/gateway/src/audit/backends.ts`, `apps/gateway/src/audit/audit.module.ts`) and its generated stub usage; the implementer records which branch and why in the Decision log.
- Out of scope / non-goals:
  - The Core-channel deadline propagation and the gateway→core breaker — [TKT-321c](TKT-321c-gateway-grpc-deadline-breaker.md) owns `grpc-options.ts` and that breaker; this ticket consumes the 321c transport, it does not rewire it.
  - The Core→AI embedding degraded path and its budget value — [TKT-292](TKT-292-g-p-embed-hop-degradation.md), [TKT-292a](TKT-292a-p-side-embed-hop-deadline-and-admission.md), [TKT-292b](TKT-292b-g-side-embed-hop-observability-and-budget.md) own the degraded path, the 250ms/500ms budget, and the P-side admission; this ticket adds only the missing concurrency cap and httpx deadline propagation, and never sets the budget value.
  - Request-id/bearer propagation to Signal — an explicit non-goal, stated in `signal-proxy.service.ts` itself (metadata parity note); this ticket changes deadlines and admission, not metadata.
  - Core→Temporal `ExecuteWorkflow` (`apps/core/internal/server/booking_grpc.go:162`, dial at `apps/core/internal/server/server.go:1513-1523`): no breaker here — Temporal is the retry layer; the breaker-on-retry composition is [TKT-321d](TKT-321d-temporal-breaker-on-retry.md)'s, and this ticket is only a recorded non-goal for this edge. The call already runs on the inbound `ctx`.
  - Core→NATS outbox relay (`apps/core/internal/audit/relay/relay.go:105-167`): no breaker — `Nats-Msg-Id` dedup (`:153-167`) plus JetStream redelivery own it; recorded non-goal.
  - Dead contracts `proto/csprng/rtc/v1/rtc.proto` and `proto/csprng/rtc/v1/group.proto`: noted only, no slice unless the implementer shows removal is trivial, recorded in the Decision log either way.
  - No Core→Signal or Signal→Core gRPC client exists in code; nothing to ticket for those edges.

## Implementation details

- **Boundary — which half is which (load-bearing):** [TKT-321c](TKT-321c-gateway-grpc-deadline-breaker.md) owns the shared transport half: `gatewayGrpcClientOptions` in `apps/gateway/src/grpc/grpc-options.ts:86-105` (caller deadline → per-call gRPC deadline) and the `gateway-core` breaker on the Core channel. This ticket owns the call-site half: the two controllers with no timeout, the Signal and OpaqueAuth clients, the AI double-proxy budget, the ops parity, the embedding bulkhead remainder, and the dead AuditService edge. The two meet at the per-call deadline: 321c produces it, 321f consumes it per call site; neither ticket hardcodes the other's value, and 321f's ACs must not pass by editing `grpc-options.ts` (that file is 321c's).
- **Deadline mechanism:** every in-scope gateway call sets a real gRPC deadline through the 321c transport; the rxjs `timeout` operator is retained only as the gateway-side fail-fast and is never the sole enforcement. Keepalive on the channel is 321c's transport concern, not re-decided here.
- **Breaker config:** name `gateway-signal` (and `ops-signal` for the C# edge); 5 failures/10s, reset 30s, `{"code":"circuit_open","retryAfter":30}` at the caller face (§2 state machine). OpaqueAuth gets an admission limit (max concurrent in-flight calls, env-configurable with a stated default), never a retry — `auth.service.ts:36,191` stays the authority.
- **Double-proxy budget:** the remaining inbound deadline is propagated from the gateway through AI to Signal; the AI proxy's `timeout=` is `min(remaining, PROXY_DEADLINE_SECONDS)`, never a fresh 5s. The 5s constant itself is unchanged.
- **Embedding remainder:** the concurrency cap is on the Core→AI `EmbedQuery` call path (bounded in-flight, fail-fast/degrade past the cap, consistent with the existing degraded path); the httpx client in `embedding_service.py:654-667` derives its timeout from the inbound gRPC deadline, clamped by the existing `request_timeout_seconds` config — the 30s default never outlives the Core budget.
- **Dead-edge branch:** fix = register `RegisterAuditServiceServer` in `server.go` with the same wiring shape as the sibling registrations (`server.go:1274-1591`); remove = delete the gateway client, module registration, and usages, leaving no dangling stub import. Either branch is one atomic commit with the rationale in the Decision log.

## Plan

1. Add timeouts to the bare `firstValueFrom` sites in `availability.controller.ts` and `booking.controller.ts` through the 321c transport.
2. Convert the Signal proxy to real per-call deadlines and add the `gateway-signal` breaker; add the OpaqueAuth deadline + admission limit (no retry).
3. Propagate the remaining deadline through the AI proxy (single end-to-end budget); add the ops C# breaker/admission parity.
4. Add the Core→AI concurrency cap and httpx inbound-deadline propagation (remainder only).
5. Fix-or-remove the dead AuditService edge and record the branch in the Decision log.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | One ticket (321f), not a 321g split for the dead AuditService edge. | The dead edge is one fix-or-remove decision inside the same gateway service-to-service lane, with its own AC; a separate ticket would add a second close bar for a single branch decision. The AC is written as a mechanical either/or so it stays checkable. | A 321g dead-edge ticket (REJECTED: bureaucracy for one branch; if removal proves non-trivial at implementation, the Decision log records the split then, with the parent map updated). |
| 2026-11-06 | Citation corrections to the survey, verified against the tree at cut time. | The survey's anchors were approximate: `signal-proxy.service.ts` lives under `apps/gateway/src/grpc/` (not `provider/`), with `PROXY_DEADLINE_MS` at `:29` and the three proxied calls at `:71,83,95`; `auth/backends.ts:54` is the `AUTH_FORWARD_DEADLINE_MS` constant, with actual rxjs timeouts at `:432`+; `tenant-journey/backends.ts:174` is a `DEADLINE_EXCEEDED` mapping line, with timeouts at `:367`+; `server.go:1513-1523` is the Temporal client dial, not `ExecuteWorkflow` (which is `booking_grpc.go:162`); `SignalProxy.cs` proxy methods run `:37-72` as cited. All citations in this ticket use the corrected lines. | Copying the survey lines verbatim (REJECTED: phantom citations would send the implementer to the wrong lines). |
| 2026-11-06 | 321c keeps the Core-channel transport+breaker; 321f takes the rest of the service-to-service surface. | 321c was cut first with that half in its Scope (`grpc-options.ts` + `gateway-core` breaker) and its ACs pin it; re-cutting the boundary now would orphan its close bar. The corrected boundary (321c = transport deadline + Core breaker; 321f = missing timeouts, Signal/OpaqueAuth, double proxy, bulkhead remainder, dead AuditService) is recorded as appended rows in 321c itself so both tickets state the same split. | Moving the Core half into 321f (REJECTED: rewrites 321c's scope and ACs); duplicating the Core breaker in both (REJECTED: two owners for one breaker). |
| 2026-11-06 | OpaqueAuth keeps its explicit no-retry; only deadline + admission are added. | `auth.service.ts:36,191` states the reason: replaying PAKE material risks consuming Signal's one-shot attempts and masking Core's reuse/revocation signals. That reasoning is sound and untouched. | Adding retry to OpaqueAuth (REJECTED: contradicts the recorded one-shot-attempt rationale). |
| 2026-11-06 | Temporal and NATS edges are recorded non-goals, not slices. | Temporal is the retry layer (breaker-on-retry is 321d's lane) and the NATS relay already dedups via `Nats-Msg-Id` with JetStream redelivery; a breaker on either would double the protection the architecture already decided. | Breakers on both (REJECTED: duplicates decided mechanisms). |

## Acceptance criteria

- [ ] AC1: **The two bare-timeout controllers carry timeouts.** Pass bar: `rg -n "timeout" apps/gateway/src/availability/availability.controller.ts apps/gateway/src/booking/booking.controller.ts` → exit 0 with at least one match per file, and `rg -n "firstValueFrom" apps/gateway/src/availability/availability.controller.ts apps/gateway/src/booking/booking.controller.ts` shows no bare call left unwrapped (operator shows each former site at `:65` and `:172,208,346,401,449,480,529` now piped through a timeout).
- [ ] AC2: **Gateway→Signal has a real deadline and a breaker.** Pass bar: `rg -n "gateway-signal" apps/gateway/src/` → exit 0, and a test asserts an open breaker returns `{"code":"circuit_open","retryAfter":30}` at the gateway face while a slow Signal call fails with `DEADLINE_EXCEEDED` before the rxjs timeout alone would fire.
- [ ] AC3: **OpaqueAuth has a deadline + admission limit and still no retry.** Pass bar: `rg -n "retry" apps/gateway/src/auth/auth.service.ts apps/gateway/src/auth/backends.ts` shows only the existing no-retry statements → exit 0, and a test asserts in-flight calls beyond the admission limit fail fast while a single call succeeds.
- [ ] AC4: **The double proxy spends one budget.** Pass bar: `cd apps/ai && python -m pytest tests -k "deadline or proxy" -q` → exit 0, with a test proving the AI→Signal `timeout=` is bounded by the remaining inbound deadline (an inbound 2s remaining yields a ≤2s downstream timeout, not a fresh 5s).
- [ ] AC5: **The embedding bulkhead remainder lands without touching the 292-owned budget.** Pass bar: `rg -n "request_timeout_seconds|httpx.Timeout" apps/ai/src/embedding_service.py` → exit 0 with the timeout derived from the inbound deadline, and `git diff --name-only` against the landing base contains no change to the 250ms/500ms budget constants in `apps/core/internal/server/pipeline_wiring.go`.
- [ ] AC6: **The dead AuditService edge is served or removed.** Pass bar: exactly one of `rg -n "RegisterAuditServiceServer" apps/core/internal/server/server.go` → exit 0 (fix branch) or `rg -n "AUDIT_GRPC_CLIENT|AuditServiceClient" apps/gateway/src/` → exit 1 with no matches (remove branch) holds, and the Decision log names the branch taken.
- [ ] AC7: **Ops C# parity.** Pass bar: `rg -n "circuit_open|CircuitOpen|admission|Admission" apps/ops/` → exit 0, and `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj -c Release` → exit 0.
- [ ] AC8: **Behaviour suites green.** Pass bar: `npx jest src/grpc src/auth src/availability src/booking` → exit 0 from `apps/gateway`.
- [ ] AC9: **Toolchain clean.** Pass bar: `npx tsc --noEmit` from `apps/gateway` → exit 0.

## Verification

```
<command 1>  → <exit 0 + summary>
```

## Files touched (TKT-321f)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-321f-service-to-service-deadlines.md` | The cut — Service-to-service deadlines, missing timeouts, and dead-edge removal | `pending` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-06 | project-manager (cutter) | The cut — Service-to-service deadlines, missing timeouts, and dead-edge removal | **No code was written and no test suite was run** — a `draft` ticket whose AC bars are RED BY DESIGN until implemented. |

## Risks / open questions

- **321c sequencing:** this ticket consumes 321c's transport; if 321c has not landed, the call-site work can be written against the 321c seam but cannot close until 321c does — order constrains start, never close.
- **Admission-limit values** (OpaqueAuth, embedding cap, ops) are stated defaults with reasoning at implementation, not fixed at cut time; the ACs require the limits exist, are bounded, and are tested, mirroring 321b's pool-limit ruling.
- **The dead-edge branch** may prove non-trivial (removal touching generated stubs); if so, the Decision log records a 321g split rather than widening this ticket silently.
