<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Breakers, backoffs and retries — family parent

- **Type:** feature
- **Priority:** P3
- **Tags:** architecture, backend, security
- **Status:** draft
- **Responsible agent:** project-manager
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`
- **Children:** [TKT-321a](TKT-321a-openbao-transit-retry-breaker.md), [TKT-321b](TKT-321b-core-db-percona-breaker.md), [TKT-321c](TKT-321c-gateway-grpc-deadline-breaker.md), [TKT-321d](TKT-321d-temporal-breaker-on-retry.md), [TKT-321e](TKT-321e-payments-readiness-breaker-prep.md), [TKT-321f](TKT-321f-service-to-service-deadlines.md)
- **Related:** [TKT-292a](TKT-292a-p-side-embed-hop-deadline-and-admission.md) (AI admission/bulkhead — already ticketed, not duplicated), [TKT-156b](TKT-156b-stripe-adapter-live.md) (Stripe adapter — payments child depends on it, does not duplicate it), [TKT-292](TKT-292-g-p-embed-hop-degradation.md) (G→P parent — gateway child coordinates, does not duplicate)

## Goal

All non-probe sync dependency calls in core and gateway carry the breaker+retry composition already decided in `docs/architecture/reliable-resilient-durable.md` §2 (5 failures/10s, 30s reset; 3 attempts, exponential+jitter), via the existing `apps/core/internal/resilience` primitives — with explicit non-goals recorded and the already-ticketed AI/payments work referenced, not duplicated.

## Background / context

Architect survey found the resilience package exists (`breaker.go`, `backoff.go`, `combine.go` — `resilience.Do(ctx, breaker, retry, fn)`, sony/gobreaker + cenk/backoff, license-cleared) but its call sites do not use it. The family map:

| Slice | Child | Status |
| ----- | ----- | ------ |
| OpenBao Transit retry+breaker | [TKT-321a](TKT-321a-openbao-transit-retry-breaker.md) | draft |
| Core DB / Percona breaker + pool limits | [TKT-321b](TKT-321b-core-db-percona-breaker.md) | draft |
| Gateway gRPC deadline propagation, then breaker | [TKT-321c](TKT-321c-gateway-grpc-deadline-breaker.md) | draft |
| Temporal SDK breaker on top of Temporal retry | [TKT-321d](TKT-321d-temporal-breaker-on-retry.md) | draft |
| Payments idempotency+breaker readiness (TKT-156b-dependent prep) | [TKT-321e](TKT-321e-payments-readiness-breaker-prep.md) | draft |
| Service-to-service deadlines, missing timeouts, dead-edge removal | [TKT-321f](TKT-321f-service-to-service-deadlines.md) | draft (scope amended 2026-11-06: Gateway→AI double-proxy skipped/deferred; Ops→Signal out-of-scope (not skipped) — correction 2026-11-06; Signal→Core OpaqueRecordService non-goal → active fail-closed breaker AC10 + AC11 — right-shape amendment 2026-11-06) |
| AI Python admission/bulkhead | [TKT-292a](TKT-292a-p-side-embed-hop-deadline-and-admission.md) — already ticketed | referenced |
| Discovery pipeline coverage (no new child — map row, discovery amendment 2026-11-06, deleg_8bf9ceac) | 321c (discovery + provider-read + tenant-journey consumers, AC6) + 292 family (embed hop: 292/292a/292b) + 321f remainder (embed-hop breaker AC12) + 321b (Stage 4 ANN `statement_timeout` AC7) | referenced — no child added, AC1 row count unchanged |

**Non-goals (recorded for the family):** Web retry:0 intentional; health probes excluded (`apps/core/internal/resilience/doc.go:15-18` — probes are a visibility layer, never breaker-wrapped); parser WASM offline (no network retry surface); Valkey reference implementation untouched; NATS async relay covered by JetStream redelivery (`reliable-resilient-durable.md` §2 retries table). **Non-goals added by the service-to-service survey (2026-11-06, see Decision log):** Core→Temporal `ExecuteWorkflow` — Temporal is the retry layer, breaker-on-retry is TKT-321d's lane (the call runs on the inbound `ctx`); Core→NATS outbox relay — `Nats-Msg-Id` dedup plus JetStream redelivery own it; dead contracts `proto/csprng/rtc/v1/rtc.proto` / `group.proto` — noted only, no slice unless removal proves trivial; request-id/bearer propagation to Signal — explicit non-goal stated in the Signal proxy itself. **Skipped by user directive (2026-11-06, deferred pending explicit re-inclusion — not permanent non-goals):** Gateway→AI→Signal double-proxy single-budget work (cut in TKT-321f, removed from its implementation scope and close gate; AC4 preserved under 321f Skipped / Deferred). **Out-of-scope for TKT-321f (correction, 2026-11-06 — not skipped, not deferred):** Ops C#→Signal parity (`apps/ops/SignalProxy.cs:38-72`, `Config.cs:31 = 5s`) — never inside 321f's scope boundary, belongs elsewhere (a separate ticket, or no ticket), carries no AC in 321f, needs no waiver/re-inclusion; it already has a real per-call gRPC deadline with UNAVAILABLE mapping, mirroring the Signal→Core OpaqueRecordService fail-closed posture (Signal→Core itself is NO LONGER a family non-goal: since the 2026-11-06 right-shape amendment it carries an active fail-closed breaker in TKT-321f AC10 + channel-reuse AC11; only retry on that edge stays out).

**Discovery non-goals (recorded 2026-11-06, see Decision log):** web retry:0 (already a family non-goal above — the discovery path has zero retries end-to-end, so no retry-amplification risk exists today; any future retry belongs at exactly one layer, never stacked); **no indexing pipeline** — `StoreEmbeddings`/`PersistEmbeddings` (`apps/core/internal/server/provider_embeddings_writer.go:31-148`) have no production caller, so no 321 child is cut for them (future-pipeline non-goal: an ingest-time idempotent upsert needs no breaker/retry semantics of its own — when an ingest pipeline with a real caller exists, it is ticketed then); **web Next.js proxy timeout (hop 2)** — the discovery web proxies (`apps/web/src/app/api/discovery/ranked/route.ts:96`, `providers/route.ts:94`) carry no timeout, but that is the web layer's concern (TKT-140 family), not the 321 family's: this family governs sync dependency calls between core/gateway runtimes, and the web fetch boundary is neither. No ticket is cut for it here; the reasoning is recorded so the gap is owned somewhere, not lost.

## Scope

- In scope:
  - The five child slices above, each one lane / one close bar.
  - The family non-goals list, recorded here so implementers do not re-litigate them.
  - Coordination references to [TKT-292a](TKT-292a-p-side-embed-hop-deadline-and-admission.md), [TKT-292](TKT-292-g-p-embed-hop-degradation.md), [TKT-292b](TKT-292b-g-side-embed-hop-observability-and-budget.md), [TKT-156b](TKT-156b-stripe-adapter-live.md).
- Out of scope / non-goals:
  - Any code implementation — this ticket is the umbrella; children carry the build.
  - AI Python admission/bulkhead — [TKT-292a](TKT-292a-p-side-embed-hop-deadline-and-admission.md) owns `embedding_service.py:304-305,356-358` upstream-timeout derivation and `grpc_server.py` admission; no remainder was identified, so no 321 child is cut for it (see Decision log).
  - Payments adapter build — [TKT-156b](TKT-156b-stripe-adapter-live.md) owns the Stripe adapter; [TKT-321e](TKT-321e-payments-readiness-breaker-prep.md) is prep/readiness only.
  - The family non-goals listed in Background.

## Implementation details

- **Thresholds are decided, not open:** `reliable-resilient-durable.md` §2 fixes open threshold 5 failures/10s, reset 30s, HTTP retry 3 attempts exponential+jitter 50–200ms initial. Children apply these; any deviation needs a dated decision-log row in the child.
- **Composition order:** Breaker (outer) + Retry (inner) per `resilience/doc.go` — transient errors absorbed inside retry, breaker opens only on persistent failure. Boundary: this parent owns the map and the non-goals; each child owns its call site's wiring and tests.
- **Probe rule:** no child wraps a probe; `doc.go:15-18` is the authority and an AC in each Go child asserts it.

## Plan

1. Record the cut in the ticket index (`docs/tickets/README.md`) in the same commit as the files.
2. Run `node scripts/gate-ticket-uniqueness.mjs` and `node scripts/gate-doc-integrity.mjs` (read-only) and record exit codes.
3. Land children in letter order start; each child appends its handoff line to the map above in its close commit.
4. Parent end-to-end proof: after all children close, run each child's AC suite in one session and record the combined gate result here.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Family is an umbrella parent (TKT-321) with lettered children 321a–321e, not sequential TKT-NNN children. | Template mandates lettered subtickets under a parent number; the uniqueness gate excludes lettered children by design, and the parent map gives reverse-chronological revert traceability. | Sequential numbers (REJECTED: loses the family grouping and the parent map the template requires); one big ticket (REJECTED: violates one-lane-one-close-bar). |
| 2026-11-06 | No child cut for AI Python admission/bulkhead; TKT-292a is referenced as the owner. | TKT-292a already covers the exact anchors (upstream timeout derivation at `embedding_service.py:304-305,356-358`, admission limit, bounded executor, shed status). Cutting a duplicate would double-implement the same seam. | A 321 AI child (REJECTED: duplicates TKT-292a); leaving the item unmentioned (REJECTED: a reader would think it was dropped, not owned). |
| 2026-11-06 | Payments slice is a dependent prep ticket (321e), not a build ticket. | TKT-156b already owns the Stripe adapter, its webhook dedup table and idempotency keys; the missing piece is the breaker/readiness wrapper that must exist when payments are built, which 156b does not carry. | Building payments here (REJECTED: duplicates 156b); omitting payments (REJECTED: the architect survey lists `payments/payments.go:229-230` as needing idempotency+breaker when built). |
| 2026-11-06 | Family extended with a sixth child, 321f (service-to-service), from the architect survey deleg_6500e01b; one ticket, no 321g split. | The survey covered hops the first cut did not (Signal, OpaqueAuth, AI double proxy, ops C#, embedding bulkhead remainder, dead AuditService) — one more lettered child keeps the family map complete, and the dead edge is a single fix-or-remove branch with a mechanical either/or AC inside that lane, so a second close bar would be bureaucracy. The scope boundary with 321c is recorded in both tickets (321c = transport deadline + Core breaker; 321f = the call-site half). Survey citations were re-verified and corrected at cut time (corrected lines are recorded in 321f's Decision log). | A 321g dead-edge ticket (REJECTED: one branch decision, not a lane); folding the findings into 321c (REJECTED: too broad for 321c's close bar, and would rewrite its scope). |
| 2026-11-06 | 321f scope amended by user directive: Gateway→AI double-proxy budget and Ops→Signal parity skipped (deferred pending explicit re-inclusion). | The user directed "321f: skip gateway->AI ops->Signal impl". Least presumptuous reading: the build is out of 321f's scope and close gate, but the work is not ruled wrong or permanently unwanted — so AC4/AC7 are preserved verbatim in 321f's new Skipped / Deferred section (template deviation, noted in 321f) rather than deleted, and parked as deferred/skipped pending re-inclusion rather than as permanent non-goals. 321f keeps: missing availability/booking timeouts, Gateway→Signal + OpaqueAuth deadline/admission, Core→AI bulkhead remainder only, dead AuditService fix-or-remove. All kept 321f file:line citations re-verified against the tree at amendment time — no phantoms, no corrections. | Implementing the two edges as cut (REJECTED: contrary to the directive); deleting AC4/AC7 (REJECTED: destroys the re-inclusion record); recording them as permanent family non-goals (REJECTED: more presumptuous than "skip"). |
| 2026-11-06 | 321f correction: Ops→Signal reclassified from Skipped/Deferred to Out-of-scope (AC7 out of Skipped/Deferred; AC4 stays skipped/deferred). | Per the user's correction ("Ops-Signal RPCs shouldnt be skipped but only out-of-scope", 2026-11-06), Ops→Signal was never inside 321f's scope boundary: Skipped/Deferred means work was in scope, the user excluded its implementation, and re-inclusion needs `## AC waivers` DEFERRED rows; out-of-scope means it needs no waiver, no re-inclusion, and no close-gate presence. The verdict mirrors the Signal→Core `OpaqueRecordService` non-goal reasoning: Ops→Signal already carries a real per-call gRPC deadline (`SignalProxy.cs:38-72`, 5s `Config.cs:31`), UNAVAILABLE mapping with code preserved, thin fail-closed read proxy, no breaker/retry needed. AC4 Gateway→AI→Signal stays exactly as skipped/deferred. | Keeping AC7 under Skipped/Deferred (REJECTED: contradicts the correction); moving AC4 to out-of-scope too (REJECTED: the Gateway→AI deferral posture was not corrected). |
| 2026-11-06 | 321f right-shape amendment registered: Signal→Core `OpaqueRecordService` non-goal → active fail-closed breaker (AC10) + channel-reuse (AC11); OpaqueAuth AC3 tightened to fail-closed breaker. | Per user directive "adopt the right shape" (2026-11-06): fail-closed is the mandatory auth policy, the breaker is the latency/resource mechanism — the correct shape is a breaker whose open state fails closed, on both OPAQUE flows. 321f's Goal/Scope/Impl/Plan/ACs updated in place; retry stays off both OPAQUE edges; AC4 stays skipped/deferred and Ops→Signal stays out-of-scope, both untouched. Citation corrections (phantom `service.rs:57` → `:64`; `records.rs:131-216` → `:131-197`) recorded in 321f only. | Keeping Signal→Core a family non-goal (REJECTED: contrary to the directive); a succeed-open breaker on either OPAQUE flow (REJECTED: violates the mandatory fail-closed auth policy). |
| 2026-11-06 | **Discovery pipeline resiliency registered in the family map + non-goals (deleg_8bf9ceac); no new child cut.** Map row added: discovery = 321c (named consumers discovery/provider-read/tenant-journey + AC6) + 292 family (embed hop, already ticketed) + 321f remainder (embed-hop breaker AC12, open → degraded) + 321b (Stage 4 ANN `statement_timeout` AC7). Non-goals recorded: web retry:0 / zero retries (no amplification today; future retry at exactly one layer); no indexing pipeline (`StoreEmbeddings`/`PersistEmbeddings` have no production caller — idempotent-upsert reasoning, ticketed only when a real ingest caller exists); web Next.js proxy timeout belongs to the web layer (TKT-140 family), not this family — recorded with reasoning, no ticket cut. AC1 row count unchanged (no child added). | The architect assessment (deleg_8bf9ceac) found the discovery path already resilient by design in most stages (degraded embed path, Stage 5/6 degrade-on-unavailable, fail-closed Stage 4 abort, best-effort Stage 8 audit) with three small gaps — the embed-hop fast-fail breaker, the Stage 4 server-side timeout, and the unnamed 321c consumers — all of which land inside existing children. A new child for a map row would be a close bar with no build behind it. Citation corrections from the discovery brief (web-proxy fetch lines `:96`/`:94`, not `:40-41`; `availability/bun_store.go:540`, not `schedule/bun_store.go`) are recorded in the children (321f), keeping this parent's map honest without duplicating the evidence. | A new 321 child for discovery (REJECTED: no new lane exists — every gap is inside an existing child's scope); cutting a ticket for the web-proxy timeout here (REJECTED: wrong family — the web fetch boundary is the TKT-140 family's, and this family's charter is core/gateway sync dependency calls). |

## Acceptance criteria

- [ ] AC1: **The children are filed, indexed, and the map above matches the index.** Pass bar: `node scripts/gate-ticket-uniqueness.mjs` → exit 0; `rg -n "TKT-321" docs/tickets/README.md` → exit 0 with 7 rows (parent + 6 children).
- [ ] AC2: **The non-goals are recorded in this parent.** Pass bar: `rg -n "Web retry:0|probes excluded|JetStream redelivery" docs/tickets/TKT-321-breakers-backoffs-retries-parent.md` → exit 0.
- [ ] AC3: **Existing overlapping tickets are referenced, not duplicated.** Pass bar: `rg -n "TKT-292a|TKT-156b" docs/tickets/TKT-321-breakers-backoffs-retries-parent.md` → exit 0.
- [ ] AC4: **All children closed, then this parent's composed proof is recorded.** Pass bar: the map above shows 321a–321e `done`, and `## Verification` carries the combined child-suite run with exit 0.

## Verification

```
<command 1>  → <exit 0 + summary>
```

## Files touched (TKT-321)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-321-breakers-backoffs-retries-parent.md` | The cut — Breakers, backoffs and retries — family parent | `pending` |
| `docs/tickets/TKT-321-breakers-backoffs-retries-parent.md` | Family extension — sixth child 321f registered, map + non-goals + AC1 row count updated | `pending` |
| `docs/tickets/TKT-321-breakers-backoffs-retries-parent.md` | 321f scope amendment registered: double-proxy + Ops parity skipped (deferred), Decision-log row appended, map + non-goals updated | `pending` |
| `docs/tickets/TKT-321-breakers-backoffs-retries-parent.md` | Correction 2026-11-06: Ops→Signal reclassified to out-of-scope (not skipped) — Decision-log row appended, family map + non-goals split (AC4 stays skipped/deferred) | `pending` |
| `docs/tickets/TKT-321-breakers-backoffs-retries-parent.md` | Right-shape amendment 2026-11-06: 321f Signal→Core disposition change registered (non-goal → AC10/AC11) — Decision-log row appended, family map + non-goals updated | `pending` |
| `docs/tickets/TKT-321-breakers-backoffs-retries-parent.md` | Discovery amendment 2026-11-06 (Refs: TKT-321, deleg_8bf9ceac): discovery coverage map row + discovery non-goals (zero retries, no indexing pipeline, web-proxy timeout → TKT-140 family); Decision-log row appended; AC1 unchanged (no child) | `pending` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-06 | project-manager (cutter) | The cut — Breakers, backoffs and retries — family parent | **No code was written and no test suite was run** — a `draft` ticket whose AC bars are RED BY DESIGN until implemented. |
| 2026-11-06 | project-manager (discovery-amendment lane) | Parent discovery amendment — family map row + discovery non-goals (ticket amendment only, no code) | No implementation attempted; map row + non-goals paragraph + Decision-log row appended; `docs/tickets/README.md` untouched (no ticket summary changed — rows only change on summary/status change, and none did); gates run read-only, exit codes in session log `docs/sessions/2026-11-06.md`. |

## Risks / open questions

- **Children are independent except 321e**, which starts only after [TKT-156b](TKT-156b-stripe-adapter-live.md) lands its port contract — order constrains start, never close.
- **Threshold drift:** if a child's measured failure rate argues for different thresholds than §2, that is a dated decision-log row in the child, never a silent retune.
