<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-373 — ADR-049 consuming build — the tenant journey executes its transitions on Temporal

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, security, architecture
- **Status:** draft
- **Responsible agent:** project-manager (dispatch pointer; moves to backend-lead at the user's dispatch ruling)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-20); (pending) backend-dev (implementation); (pending) backend-testing (testing + coverage); (pending) QA (static gate); (pending) backend-lead (QA-stage code review, `A` floor); (pending) backend-lead (closer)
- **Created:** 2026-11-20
- **Created at HEAD:** `5a93666bbc9b374d7c130cc61ffcf40be1a86a5e` (short `5a93666bb`; re-measured at cut 2026-11-20 — the ADR's F-REPIN anchors at `35d6e61f2` still resolve to the same lines in `apps/core/internal/journey/service.go`)
- **Linked ADRs:** [ADR-049 — tenant journey Temporal transition carrier](../adr/ADR-049-tenant-journey-temporal-transition-carrier.md) (`accepted` 2026-11-20, overall B+; the ruling this build consumes) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) (accepted; the frozen machine and §6 workflow shape) · [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) (accepted; the two-phase table, tokens, timers, D9 audit invariant) · [ADR-002](../adr/ADR-002-temporal-workflows.md) (accepted; shared `csprng-onboarding` namespace, opaque envelopes, history privacy) · [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) (accepted; transport, 401-recovery affordance, `invalid_transition` class) · [ADR-041d](../adr/ADR-041d-universal-journey-state-streaming.md) (accepted; the projection arc) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) (accepted; the confirm-seam corroboration reads)
- **Linked tickets:** [TKT-368a](TKT-368a-temporal-sdk-swap-and-worker.md) (SDK swap/worker — prerequisite, not this ticket's work) · [TKT-368b](TKT-368b-lifecycle-machine-widening-migration.md) · [TKT-368c](TKT-368c-lifecycle-sweep-timers.md) · [TKT-368e](TKT-368e-empty-tenant-pending-accept-reaper.md) · [TKT-368f](TKT-368f-deleted-purge-executor.md) (named prerequisites of the gated rows — see Prerequisites) · [TKT-316m](TKT-316m-tenant-journey-universal-streaming-build.md) (after-commit emitter this ticket drives)
- **Parent:** none — standalone consuming build. [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) is the tenant-admin onboard **mockup/docs** family and owns no carrier; [TKT-368](TKT-368-tenant-grace-lifecycle-temporal-family.md) is ADR-011a's sibling family with its own cut. ADR-049 is a cross-parent carrier ruling; hanging this build under either would invent an ownership the record does not give.
- **Linked sessions:** `docs/sessions/2026-11-20.md`
- **Depends on:** the named prerequisites in `## Prerequisites`; **no dispatch until the user rules it at a recorded HEAD.** Draft-ticket pre-flight ([TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md), two read-only lanes, max 10 passes) is owed before any promotion to `open`.

> **Priority justification (P2).** P2 = data-integrity risk in landed code (README band table): the landed in-process executor has no durability across restart, so a `provisioning_failed → provisioning` advance loses the tenant's only writer if the process drops mid-transition (ADR-049 Alternatives rejection (i)), and the HEAD `/complete` request-path status write is a non-durable status advance. Not P3: this is not merely enabling work waiting its turn — the unsound retry/carrier rule is already in committed code. Not P1: no committed path returns a wrong answer to a caller today. Not P0: no live cross-tenant breach or money movement is occurring because of this path.

## Goal

When this ticket is done, every one of the 19 transitions in [ADR-049](../adr/ADR-049-tenant-journey-temporal-transition-carrier.md) D2 commits as a durable Temporal workflow execution in the shared `csprng-onboarding` namespace: the request path only enqueues/signals and bound-polls for the terminal class, one combined `TransitionAndAudit`-shaped seam applies a fail-closed CAS predecessor predicate and emits the single mask-only audit row on the same transaction, unlisted edges and undecidable evidence refuse with zero writes and one refusal audit row, and `JourneyStepCompleted` is emitted only after commit. The D1 interim tolerance for the Half-1 `/complete` request-path status write is retired: `/complete` rides the workflow. The D2 table is pinned machine-checkably as the exact closed edge set.

## Requirements

- **R1 — Durable carrier, not a synchronous status write.** Every D2 edge commits through a Temporal workflow in the shared `csprng-onboarding` namespace, one execution per tenant per lifecycle epoch; the request path only enqueues/signals the workflow and bound-polls its terminal class, never writes `tenants.status`. **Exit criterion:** retire the Half-1 request-path `t.Status = StatusProvisioning` write at `apps/core/internal/journey/service.go:825` (paired `s.Tenants.Update` at `:827`; re-measured at cut HEAD `5a93666bb`, the ADR's F-REPIN pins at `35d6e61f2`) and route `/complete` through the workflow; ADR-049 D1's interim tolerance ends here. Supersedes: none (this is the exit criterion ADR-049 D1 / Deferred row 126 itself names, not a change to it).
- **R2 — One combined transaction seam; no other status writer.** A `TransitionAndAudit`-shaped seam opens ONE transaction, applies the CAS predicate `WHERE status = <predecessor>`, writes the status cell and the single D9 audit row on that same handle; zero rows affected ⇒ refuse with zero writes and exactly one refusal audit row. No request-path caller writes the `tenants.status` cell anywhere else — the ADR-049 D7(8) census (`service.go:825/833/871/879/908` and their paired `Tenants.Update` handles `827/835/873/881/910`, at cut) is emptied by this build, leaving only the carrier-bound settle writers in `provision_workflow_complete.go` and the byte-verbatim CAS-definition site `store_bun_adapter.go:141-152`. Supersedes: none (ADR-049 D4(vi) pins this seam as a build obligation; this ticket satisfies it).
- **R3 — Closed transition set, machine-pinned.** The 19-row ADR-049 D2 table is the exact closed edge set: no added edge, no missing edge, no silent re-ordering; guard exclusions are exhaustive over every row × every direction; one parallel writer wins a CAS race and the loser writes nothing; every unlisted edge (including `active → deleted`) refuses as 409 `{"code":"invalid_transition"}` with one audit row and zero writes. Supersedes: none (verbatim implementation of ADR-049 D2 and D7 rows 1–4).
- **R4 — Fail-closed refusal and privacy barrier.** Temporal engine down/unreachable ⇒ visible refusal plus the ADR-041 D6 recovery affordance, never a partial advance or last-write-wins; undecidable evidence ⇒ remain at the current state, alert, one refusal audit row; replay is idempotent (workflowID dedup plus effect-idempotent activities); exactly one mask-only `(tenant_id, transition-class-or-refusal-class, verdict)` row per transition and per refusal, with no third class without an ADR; workflow inputs/outputs carry opaque envelopes only — no PII, card data, or identity record in Temporal history, and no PII in logs. Supersedes: none (ADR-049 D5 / D9 / ADR-002 history privacy).
- **R5 — Projection after commit.** `getTenant`/`getStatus` remain synchronous reads; `JourneyStepCompleted` is emitted only after the status transaction commits, never co-transactionalised with the D9 audit row. Supersedes: none (ADR-049 D6; ADR-041d remains the projection arc).

## Background / context

[ADR-049](../adr/ADR-049-tenant-journey-temporal-transition-carrier.md) was accepted by the user on 2026-11-20 (verbatim "ok accept adr", grade B+: `backend-lead` B+ buildability, `security` A− fail-closed) after dual valid-half ACCEPT at HEAD `408ab8d45` and promotion at `8024744d6`. Its `## Deferred` section and its own header (`:8`) say plainly that the ADR is design-only and that the consuming build needs **its own ticket and a separate user dispatch ruling**. This ticket is that ticket; it is cut at `draft` and nothing here dispatches implementation.

Measured at cut HEAD `5a93666bbc9b374d7c130cc61ffcf40be1a86a5e` (short `5a93666bb`), re-run rather than inherited from the ADR:

- `apps/core/internal/journey/service.go`: `:825` `t.Status = StatusProvisioning` with paired `:827` `s.Tenants.Update` (the Half-1 `/complete` junction — the R1 exit criterion); fail leg `:833`/`:835`; retry re-enter `:871`/`:873`; retry fail `:879`/`:881`; abandon `:908`/`:910`; D5(v) 409 guards `:822` (`cannot complete from status`) and `:861` (`retry is only valid from provisioning_failed`). All match ADR-049's F-REPIN ledger at `35d6e61f2` — no further drift at this cut.
- The D5(v) wire answer stays 409 `{"code":"invalid_transition"}` (`contracts_draft.go:240` doc, `errors.go:17`, `service_test.go:405` subtest): this ticket pins the class and code, not a migration. Any status-code change is a wire change riding a separate dispatch review, never a silent re-map here.
- `apps/core/internal/journey/provision_workflow.go:86` still holds `WorkflowIDForTenant`; the in-process executor remains the transitional leg (ADR-049 D1). The SDK swap that makes any of this durable belongs to TKT-368a and is **not** done by this ticket.
- The D4(vi) combined seam does not exist at HEAD: `TenantStore.Update` (`store_bun_adapter.go:141-152`) runs on a plain handle; `PlatformAuditLogger.Log` (`platform_logger.go:64,:135-139`) opens its own transaction. D7 rows 3/4 are unimplementable until this ticket ships the seam — a build blocker, not an optional extra.
- The four Half-2 tokens (`pending`, `pending_accept`, `waiting_for_payment`, `past_due`) are absent from tracked code; their widening is TKT-368b's. Rows 6–14 therefore cannot be expressed at this cut (see Prerequisites and Plan).

## Scope

- In scope:
  - The combined `TransitionAndAudit`-shaped seam: one transaction, CAS predecessor predicate, one status write, one mask-only audit row, refusal with zero writes on zero rows affected (D4(iii)/(vi), D7 rows 3/4).
  - The workflow-side per-edge transition handlers for the D2 rows namespaced to `csprng-onboarding`, plus the request-path enqueue/signal + bound-poll seam that replaces direct status writes (D1, D3, D4).
  - The D1/D7(8) exit criterion: retire the `/complete` request-path status write at `service.go:825` and empty the request-path writer census.
  - The D7 enforcement suite (rows 1–8): `contracts_test` equal-set pin, `TestGuardExclusionExhaustive`, CAS parallel-write single-winner test, refusal-zero-writes test, PII grep, after-commit emission-order test, engine-down conformance test, and the static no-foreign-writer gate — **folded into this ticket's AC block** (see Decision log).
  - D5 fail-closed refusal paths (engine down, undecidable) and the D9 audit invariant for every transition and refusal.
  - The after-commit `JourneyStepCompleted` emission using the TKT-316m emitter, and the D6 ordering proof (audit inside the tx, event after commit).
  - Phased delivery: Phase 1 (HEAD-frozen edges) first; rows 6–14 and 17/18 added in their own gated slices as prerequisites land.
- Out of scope / non-goals:
  - **TKT-368a's work:** SDK swap, worker/client wiring, workflow registration, namespace binding, retry policy and workflowID dedup infrastructure. This ticket consumes that seam; it does not build or improvise it. If TKT-368a has not landed, this lane records the blocker and stops — no in-process stand-in is promoted to a carrier.
  - **TKT-368b/c/e/f's work:** token widening and CHECK re-ADD, timer/scheduler values, reaper and purge execution. This ticket consumes the widened tokens only when they exist; it never mints a token or invents a dwell/cadence number.
  - **ADR-011 / ADR-011a / ADR-041 / ADR-041d / ADR-027a / ADR-012a bytes:** frozen. No migration, no status-CHECK widening, no wire-enum change, no new state value, no founder-lane (`apps/admin` `/onboarding/*`) code. The founder-lane `/complete` interim write stays under ADR-027a's ruling until a separate user ruling makes that lane ride this carrier.
  - **Ops/browser work:** the ADR-041 D6 recovery affordance must already exist in `apps/ops`; this ticket pins the refusal contract it renders, not its markup. Ops never calls the gateway; pages never call core (ADR-041 D13/D3).
  - **Booking, billing settlement, production gate:** ADR-003/007/002 own booking; ADR-012a owns the confirm seam's internals; production go-live waits the user's cutover ruling.
  - **WorkflowID exact format, signal/update vocabulary, bound-poll deadline, Half-2 dwell/cadence values:** user/product-ruled at the consuming cut; recorded, never invented by the implementer (see Open questions).

## Prerequisites

Named, not created or dispatched by this ticket. Each remains its owner's dispatch ruling.

| Prerequisite | What it unblocks | Owner | Stop line |
| ------------ | ---------------- | ----- | --------- |
| [TKT-368a](TKT-368a-temporal-sdk-swap-and-worker.md) — SDK swap, worker/client, registration, namespace binding | every D2 row's durability; Phase 1 cannot start without it | backend-dev (user dispatch) | worker/client absent ⇒ record the blocker and stop; never substitute the in-process executor as carrier |
| [TKT-368b](TKT-368b-lifecycle-machine-widening-migration.md) — four persisted tokens + `AllowedTransitions` widening + CHECK re-ADD | rows 6–14 expressibility at all | database/backend (user dispatch) | token missing ⇒ refuse at the guard; never mint a value |
| [TKT-368c](TKT-368c-lifecycle-sweep-timers.md) — T+30/T+60/T+90 sweeps and notice schedulers | rows 9/14/16 timer legs | backend (user dispatch) | timer absent ⇒ leg stays gated; no cron/goroutine stand-in |
| [TKT-368e](TKT-368e-empty-tenant-pending-accept-reaper.md) / [TKT-368f](TKT-368f-deleted-purge-executor.md) | row 7 residue / row 18 purge-signoff carrier | backend/security (user dispatch) | carrier absent ⇒ row 17/18 stay gated |
| Phase-2 wizard completion carrier (which op fires phase-2 `active`) | rows 8–10 verification | user + backend-lead | unruled ⇒ rows 8–10 have no completion fact; do not invent one |
| WorkflowID format + saga-kind vocabulary; signal/update vocabulary + per-edge handlers | the executor and request-path contract | user ruling at the consuming cut (ADR-049 Deferred rows 115–116) | unruled ⇒ no first commit that hardcodes a format or signal name |
| Half-1 → Half-2 cutover; production gate declaration (ops cadence, poll stage, cutover owner) | Phase 2 readiness and production go-live | user + devops-lead | no production traffic until the user's cutover ruling |
| Venue for the live durability smoke: scratch Postgres `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, env `CSPRNG_RLS_TEST_DATABASE_URL`, up-to `000051_plan_manifest` (ADR-049 Deferred row 118); pod-scoped `emptyDir`, reset by recreating `pgtest` | live smoke for rows 8/12/13; the D7 suite's venue half | this lane, via the sanctioned venue | probe 15432 before declaring down; closed port ⇒ pod unscheduled — record and stop. **Never 5432, never improvise a role/database.** Tests themselves run infra-free on a fake adapter behind a seam; the dev adapter refuses to boot in production. |

## Implementation details

The details this ticket commits to. Any value not fixed here and in ADR-049 remains a named open question in `## Risks / open questions` — the implementer does not fill it in silently.

- **Carrier shape:** one Temporal workflow execution per tenant per lifecycle epoch in namespace `csprng-onboarding` (shared, never per-tenant — ADR-002 `:41`). `workflowID` is derived deterministically from `tenants.id` and the saga kind; the **exact format and saga-kind vocabulary are a user ruling at the consuming cut and are never invented in the build's first commit** (ADR-049 D3, Deferred row 115). At cut the HEAD seam is `WorkflowIDForTenant` (`provision_workflow.go:86`, `tenant-provision-{id}` from TKT-368a); whether a saga-kind suffix is added is the ruled value.
- **Request path:** the handler enqueues/signals the workflow and bound-polls its terminal class; 202 on enqueue, 409 `{"code":"invalid_transition"}` for an unlisted edge, visible refusal plus the ADR-041 D6 recovery affordance when the engine is down. The bound-poll deadline is a ruled resource-limit value at dispatch — never an unbounded wait, never a guessed constant. Signal/update vocabulary and per-edge handler names are ruled at the consuming cut (Deferred row 116), not invented here.
- **Combined seam:** a `TransitionAndAudit`-shaped function opening exactly one transaction on one handle, applying the CAS `UPDATE tenants SET status = $new WHERE id = $id AND status = $predecessor`, checking affected rows, and writing `(tenant_id, transition-class-or-refusal-class, verdict)` on the same transaction; mask-only per ADR-012 `:83` / ADR-011a D9 — no slug, no card data, no identity record. The CAS predicate definition site `store_bun_adapter.go:141-152` stays byte-verbatim; guard ordering is plans/precondition reads (fail-closed) → CAS → same-tx status + audit write → commit.
- **Projection:** audit row inside the D4 transaction; `JourneyStepCompleted` (event id / stage / committed_at) emitted after commit via the TKT-316m emitter (`apps/core/internal/audit/journey_step_completed.go`, `apps/core/internal/journey/emit.go`). Co-transactionalising the two reintroduces the TKT-316m failure class and is forbidden (ADR-049 D6).
- **Envelopes:** workflow inputs/outputs are opaque bytes/base64 only; SDK-boundary validation enforces the class; history retention after settlement + dispute window per ADR-002 `:23-29`. Refusal and transition audit rows carry exactly one of the registered classes — no third class without an ADR.
- **Consumed-interface boundaries:** TKT-368a owns the SDK/worker/client, registration, namespace binding and retry policy; this ticket owns the per-edge handlers, the combined seam and the request-path re-route. TKT-368b owns token widening and CHECK re-ADD; this ticket only reads the resulting tokens and refuses when a read is undecidable. ADR-012a / TKT-316h own the confirm-seam read used by rows 8/12/13/15; this ticket pins its CAS predicate to that read and refuses when the read cannot be made. TKT-316m owns the emitter; this ticket owns the after-commit call site. ADR-041 owns the browser-facing D6 affordance; this ticket owns the core-side refusal contract it renders.
- **The exact D2 closed set** (authoritative text: [ADR-049 D2](../adr/ADR-049-tenant-journey-temporal-transition-carrier.md#decision)). Reproduced here so the build needs no contract invention:

| # | Edge | Class | Corroboration law (binding) |
| - | ---- | ----- | --------------------------- |
| 1 | `pending → wizard_in_progress` | new (ADR-011a D11/D3) | First save / step-1 wizard dispatch only; B1 out-of-band mint or in-app row open; one row, never a second; any other source refused |
| 2 | `wizard_in_progress → provisioning` | HEAD, frozen | Half-1 wizard completion; **D1 interim write at `service.go:825` is retired by this ticket's R1** |
| 3 | `wizard_in_progress → abandoned` | HEAD, frozen | Wizard terminal; slug reap class only here |
| 4 | `provisioning → provisioning_failed` | HEAD, frozen | Provisioning-step failure; retryable |
| 5 | `provisioning_failed → provisioning` | HEAD, frozen | Retry edge; same workflow re-entered (workflowID dedup) |
| 6 | `provisioning → pending_accept` | new (ADR-011a D11) | Only source edge into `pending_accept` — provisioning completing; any other source refused fail-closed; supersedes the premature `provisioning → waiting_for_payment` edge |
| 7 | `pending_accept → waiting_for_payment` | new (ADR-011a D11) | Invite-accept fact only; binding on the accept event lives at enrollment; **no `invite_accepted` state exists or may be minted** |
| 8 | `waiting_for_payment → wizard_in_progress` (phase 2) | new (ADR-011a D11) | Exit (a) — first captured payment ≥ 0 at the subscription seam, corroborated by `invoice.*` ingress; phase-2 shared token, role/audience discriminates; undecidable ⇒ refuse and remain |
| 9 | `waiting_for_payment → past_due` | new (ADR-011a D11) | Exit (b) — dunning exhaustion only: final-class `invoice.payment_failed` with `next_payment_attempt == null`; never the first failed attempt; undecidable ⇒ refuse and remain |
| 10 | `wizard_in_progress → active` (phase 2) | new (ADR-011a D11) | Phase-2 market-lane wizard completion; the exact completion carrier is named at the consuming build, never invented here |
| 11 | `provisioning → active` | HEAD, frozen | Half-1 founder path only; market-lane Half-2 activation is rows 6–10, never this edge |
| 12 | `active → past_due` | new (ADR-011a D2) | Only at the confirm attach/swap failure surface; undecidable ⇒ refuse + alert + audit |
| 13 | `past_due → active` | new (ADR-011a D5) | Payment confirmed at the attach/swap confirm seam; retry classes unchanged |
| 14 | `past_due → suspended` | new (ADR-011a D1) | T+30 sweep only |
| 15 | `suspended → active` | HEAD, reused | Payment confirmation **plus** idempotent re-provision (namespace/schema/mount/prefix); slug and tenant id unchanged |
| 16 | `suspended → deleted` | HEAD, reused verbatim | Unchanged |
| 17 | `deleted → (restore)` | new (ADR-011a D5) | Operator-assisted only; payment confirmed; purge not started; workflow-terminal ∧ schema-exists ∧ key-material-exists, all fail-closed |
| 18 | `deleted → purge` | new (ADR-011a D7) | Dual-control escrow-then-destroy; operator sign-off; never at an automated timer alone; no edge back |
| 19 | `active → suspended` | HEAD, reused verbatim | Operator/pause class only; T+30 sweep and payment-failure legs live at rows 12/14; refuses otherwise ⇒ `invalid_transition` |

  **No other edges exist.** `active → deleted` is excluded by ADR-011a `:170` — never executed, never admitted, one audit row at the guard, zero writes. No edge out of purge; `pending` edges only to `wizard_in_progress`; `pending_accept` only to `waiting_for_payment`; `waiting_for_payment` exactly rows 8/9. Unlisted ⇒ 409 `invalid_transition`, one audit row, zero writes.
- **Enforcement surface names:** `contracts_test` equal-set pin over the 19 rows; `TestGuardExclusionExhaustive` (every row × both directions); CAS parallel-write single-winner test; refusal-zero-writes test; PII grep over workflow arguments/results; after-commit emission-order test; engine-down conformance test against the ADR-041 D6 affordance; static gate: no non-workflow caller writes `tenants.status`. D7(8)'s at-cut census is the baseline to empty, not a permit to keep writes.
- **Venue split:** tests run with a fake Temporal adapter and in-memory/fake stores behind seams (no DSN, no service, fail-closed if a dev adapter is ever pointed at production); the live durability smoke uses only the sanctioned scratch venue on 15432 named in `## Prerequisites`.

## Plan

1. **Phase 1 — HEAD-frozen edges (first demoable slice).** Rows 2, 3, 4, 5, 11, 15, 16, 19. Ship the D4(vi) combined seam, the workflow enqueue/signal + bound-poll request path, the R1 `/complete` re-route (retire `service.go:825`), the D5 refusal paths, the D9 audit invariant, the D6 after-commit emitter call, and the D7 suite scoped to these edges plus the static census gate. Gated only on TKT-368a and the two ruled vocabulary values (workflowID format, signal names) — all tokens already exist at HEAD. Close bar: AC1–AC10 for the Phase-1 subset.
2. **Phase 2 — Half-2 two-phase legs.** Rows 6, 7, 8, 9, 10, 12, 13, 14. Each lands only after its named prerequisite (TKT-368b/368c, the phase-2 completion carrier, the confirm-seam reads, the workflowID/signal rulings) is landed and re-measured; rows 8/12/13 carry the `000051_plan_manifest` venue obligation. No new wire token and no invented cadence; the D2 table's exact row text is the contract.
3. **Phase 3 — terminal legs.** Rows 17 and 18. Gated on the row-17 tri-read probe (workflow-terminal ∧ schema-exists ∧ key-material-exists) and the row-18 purge-signoff carrier / FD-Rehearsal; production go-live additionally waits the user's production gate declaration.
4. **QA gate (owner: testing + QA agents + team lead):** run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), static analysis (`go vet ./...`, `go tool staticcheck -checks SA1019 ./...` on touched packages), and a **team lead** QA-stage code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. The reviewer also grades this ticket's implementation-detail quality (B− floor) and verifies every landing file carries a `Refs: TKT-373` footer with a clean ticket-path working tree.
5. **Lead close-out (owner: team lead):** verify 100% ACs ticked with pasted evidence, all commits landed, `## Files touched` filled with short SHAs, QA + doc-integrity cited from `## Audit`; record the close verdict + commit SHAs and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-20 | Cut TKT-373 at `draft` as the consuming build for the accepted ADR-049 | ADR-049's header `:8` and its final decision-log row say design-only: acceptance authorizes no implementation and the consuming build needs its own ticket plus a separate user dispatch word. This ticket is cut in response to the user's word "cut" after acceptance; it commits nothing to the build lane. | Dispatching implementation straight from the accepted ADR (rejected — the ADR explicitly disclaims dispatch); flipping to `open` at cut (rejected — pre-flight has not run). |
| 2026-11-20 | Binding scope = R1–R5, derived from ADR-049 D1/D2/D4/D5/D6/D7; the D2 table is carried verbatim in Implementation details | A ticket's Requirements are implementation law and must be AC-traceable; carrying the 19-row closed set in the ticket removes the "invent a contract" freedom that produced the TKT-207c media-plane failure. Every rule here implements an ADR pin rather than silently amending one, so each carries `Supersedes: none`. | Re-ruling the FSM or any token (rejected — ADR-011/011a byte-frozen); leaving the carrier choice to the implementer (rejected — that is the exact fork ADR-049 was accepted to pre-empt). |
| 2026-11-20 | Phased plan: Phase 1 HEAD-frozen edges (rows 2/3/4/5/11/15/16/19); Phase 2 rows 6–14 gated on named prerequisites; Phase 3 rows 17/18 gated on restore probe and purge sign-off | Rows 6–14 are not expressible at HEAD (tokens absent; completion carrier, timer and vocabulary unruled), so a big-bang close bar would be vacuous. Phase 1 is demoable once TKT-368a and the two ruled vocabulary values land, and it retires the D1 interim write — the highest-value honest increment. | Single big-bang build (rejected — half the edges have no carrier input at cut); one ticket per edge (rejected — one combined seam and one D9 invariant would be forked across 19 closes). |
| 2026-11-20 | Enforcement suite (ADR-049 D7 rows 1–8) is **folded into this ticket as its AC block**, not a separate ticket | D7 rows 1–8 are the close bars of R1–R5: the equal-set pin, exhaustive guard, CAS winner, refusal-zero-writes, PII grep, emission order, engine-down conformance and the static census gate. A separate ticket would allow the carrier to close green while its invariant is unbuilt, and would split one invariant across two handoffs; the `000051_plan_manifest` venue obligation for rows 8/12/13 travels with the slice that exercises those rows. ADR-049 Deferred row 123 leaves the choice to this cut and either choice is lawful. | Own enforcement ticket (rejected — orphaned close bar and cross-ticket handoff for a single invariant; the census gate is the proof the carrier is safe, not an optional extra). |
| 2026-11-20 | Priority P2 (data-integrity risk in landed code) | The landed in-process executor drops the tenant's only writer on restart mid-`provisioning_failed → provisioning`, and the HEAD `/complete` status write is non-durable — committed code can lose or double-apply tenant state. The README band P2 names exactly that risk; P3 (enabling work) understates an existing integrity defect and would push this behind unrelated enabling tickets. | P3 (rejected — understates committed-code risk); P1 (rejected — no wrong answer returned to a caller today); P0 (rejected — no live breach or mis-moved money). |
| 2026-11-20 | Parent: none (standalone); tags `backend, security, architecture` (max 3, most-specific first) | TKT-316 is the tenant-admin mockup/docs family, TKT-368 is ADR-011a's grace family — neither owns a cross-parent carrier ruling. Mirroring ADR-049's three tags in most-specific-first order satisfies the README taxonomy without inventing a family. | Hanging under TKT-316 or TKT-368 (rejected — invents an ownership the record does not give); adding a fourth tag (rejected — README cap of 3). |
| 2026-11-20 | Status stays `draft`; no implementation dispatched | Draft-ticket pre-flight (TKT-258: two read-only lanes, every AC bar checked for mechanical passability, max 10 passes) is owed before `open`, and dispatch remains the user's explicit word at a recorded HEAD. The ACs here are close bars for the built slice, specified as runnable commands with expected exit/output; their truth is graded at QA, not at cut. | Promoting on the ADR's acceptance alone (rejected — acceptance and pre-flight are separate gates); dispatching now (rejected — user-only, and the prerequisites are unlanded). |
| 2026-11-20 | Deferred values are recorded, never invented: workflowID format, signal/update vocabulary, bound-poll deadline, Half-2 dwell/notice cadence, any 409→422 wire migration | ADR-049 D3 and Deferred rows 115–117/119–120 put these with the user/product at the consuming cut; a first land commit that hardcodes any of them would launder an unruled value into a contract. Open questions below name each owner. | Guessing a format/signal/number to make Phase 1 start (rejected — violates the accepted ADR and the pin-consumption discipline); silently re-mapping the 409 wire answer (rejected — a wire change needs its own dispatch review). |

## Acceptance criteria

Each AC is a close bar for the built slice, not a claim of green at cut. Commands and expected outputs are mechanical; paste the run into `## Verification` at close.

- [ ] **AC1 — `/complete` rides the workflow; the D1 interim write is gone (R1).** `git grep -n 't.Status = StatusProvisioning' -- apps/core/internal/journey/service.go` → exit 1, zero matches (the `service.go:825` write retired; census re-measured at dispatch). `go test ./internal/journey/ -run '^TestCompleteTenantRoutesThroughWorkflow$' -count=1` → exit 0, `--- PASS`, asserting a fake Temporal adapter received the enqueue/signal and the tenant row was unchanged before the workflow's terminal class; a 202 is returned on enqueue.
- [ ] **AC2 — one combined transaction (R2).** `go test ./internal/journey/ -run '^TestTransitionAndAuditSingleTransaction$' -count=1` → exit 0, `--- PASS`: one tx handle carries the byte-pinned CAS predicate and both writes (status + one mask-only audit row); no second `BeginTx` on that path.
- [ ] **AC3 — request-path census emptied (R2).** `git grep -n -E 't\.Status = Status(Provisioning|ProvisioningFailed|Abandoned|Active|Suspended|Deleted|PendingAccept|WaitingForPayment|PastDue)' -- apps/core/internal/journey/` → zero hits outside `provision_workflow*.go` (exit 1 for the request-path set); the at-cut lines `service.go:825/833/871/879/908` and their `Tenants.Update` pairs are gone; the D7(8) static gate returns exit 0.
- [ ] **AC4 — D2 exact closed set (R3).** `go test ./internal/journey/ -run '^TestD2TransitionTableEqualSet$' -count=1` → exit 0, `--- PASS`: the live table equals the 19-row ADR-049 D2 set exactly — no missing, no extra — and `active → deleted`, purge out-edges and all other unlisted edges are absent.
- [ ] **AC5 — exhaustive guard directions (R3).** `go test ./internal/journey/ -run '^TestGuardExclusionExhaustive$' -count=1` → exit 0, `--- PASS`: every row passes at its predecessor predicate and refuses at every other direction.
- [ ] **AC6 — CAS race has exactly one winner (R3).** `go test ./internal/journey/ -run '^TestCASParallelWriteSingleWinner$' -count=1 -race` → exit 0, `--- PASS`: one commit, zero status writes for the loser, two audit rows total (one transition, one refusal).
- [ ] **AC7 — unlisted edge refuses 409 with zero writes (R3).** `go test ./internal/journey/ -run '^TestInvalidTransitionReturns409$' -count=1` → exit 0, `--- PASS`: 409 `{"code":"invalid_transition"}` from the `contracts_draft.go:240` / `errors.go:17` shape for an unlisted edge, one refusal audit row, zero status writes.
- [ ] **AC8 — fail-closed engine-down and undecidable (R4).** `go test ./internal/journey/ -run '^TestEngineDownRefusesVisible$' -count=1` and `go test ./internal/journey/ -run '^TestUndecidableRemains$' -count=1` → exit 0, `--- PASS`: engine down yields a visible refusal carrying the ADR-041 D6 recovery affordance contract and no partial advance; undecidable evidence leaves the status unchanged, alerts, and writes one refusal row.
- [ ] **AC9 — no PII in history or logs (R4).** `go test ./internal/journey/ -run '^TestOpaqueEnvelopesOnly$' -count=1` → exit 0, `--- PASS`; PII grep over workflow argument/result types and emitted audit rows (no slug, card data, email or identity field) → zero matches (exit 1 on the grep); audit rows carry only registered mask-only classes.
- [ ] **AC10 — emit after commit (R5).** `go test ./internal/journey/ -run '^TestJourneyStepCompletedAfterCommit$' -count=1` → exit 0, `--- PASS`: the fake publisher records `commit` before `JourneyStepCompleted`, the D9 audit row is inside the transaction, and `getTenant`/`getStatus` remain synchronous reads with no event publication before commit.

## Verification

Commands run at cut (2026-11-20, HEAD `5a93666bbc9b374d7c130cc61ffcf40be1a86a5e`) and their evidence:

```
git rev-parse --short HEAD                          → 5a93666bb
node scripts/gate-doc-integrity.mjs --quiet        → REGRESSION=0; HISTORICAL-DISCLOSED=301; PLACEHOLDER=1; UNDATED=1; VERDICT PASS; exit 0
node scripts/gate-ticket-uniqueness.mjs             → PASS, 0 duplicate numeric IDs
node scripts/gate-ticket-scope-clarity.mjs --staged → REGRESSION=0; VERDICT PASS; exit 0
grep -n 'StatusProvisioning\|cannot complete from\|retry is only valid' apps/core/internal/journey/service.go
                                                    → :822 guard, :825 write, :833 fail, :861 guard, :871 retry, :879 fail, :908 abandon
```

Build-slice evidence (tests, coverage, `go vet`, code review, doc integrity) is pasted here at close by the implementing lane; nothing above claims the build is green — it is a draft.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | backend-testing | QA gate: scoped `go test ./... -coverprofile=coverage.out` + `go tool cover -func=coverage.out` | (pending) exit 0; coverage per `internal/` package ≥ 60% |
| (pending) | QA | Static gate: `go vet ./...` + `go tool staticcheck -checks SA1019 ./...` on touched packages | (pending) exit 0; no findings |
| (pending) | backend-lead | **Code review (QA stage) — grade A or A+** | (pending) per-criterion findings with file:line evidence; author is never the reviewer |
| (pending) | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | (pending) exit 0; REGRESSION 0; HISTORICAL-DISCLOSED reported, never rewritten |
| (pending) | backend-lead | Close verdict + commits: `git log --format='%H %s'` | (pending) ACs 10/10 ticked; QA + doc integrity cited; Status → done |

## Files touched (TKT-373)

| File | Date | Commit |
| ---- | ---- | ------ |
| (landing files recorded at close — production paths, tests, scripts, and any doc syncs) | — | — |

## Risks / open questions

- **Ruled values still owed (block Phase 1's first commit, not invented here):** exact workflowID format and saga-kind vocabulary (owner: user + architect + backend-lead, ADR-049 Deferred 115); signal/update vocabulary and per-edge handler names (backend-lead + security, Deferred 116); bound-poll deadline and retry/timer values for the Half-1 legs (backend-lead; product rules Half-2 dwell values, Deferred 117). No implementation starts on an unruled value.
- **Prerequisites unlanded:** TKT-368a is `open` (not done) at cut — without its worker/client nothing is durable; TKT-368b/368c/368e/368f are `draft`; the phase-2 wizard completion carrier, the Half-1 → Half-2 cutover and the production gate declaration are user-ruled. Rows 6–14 and 17/18 cannot close until their named prerequisite lands and is re-measured.
- **Row 8/12/13 corroboration:** dunning exhaustion (`next_payment_attempt == null` on final-class `invoice.payment_failed`) and the confirm-seam reads must be observable at the guard instant; if the read is undecidable the only lawful outcome is refusal and remaining in state — never a best-effort advance.
- **Wire shape:** the 409 `invalid_transition` answer is pinned at HEAD bytes; a later 422-class migration is a wire change with its own dispatch review, never a silent re-map in this build.
- **Founder lane:** `apps/admin` `/onboarding/*` carries no ADR-041 D6 affordance at HEAD; this ticket does not ride that lane. Any future founder-lane ride owes an equivalent-or-better recovery surface at that cut.
- **Venue:** the scratch Postgres on 15432 is disposable (`emptyDir`); probe before declaring down, never fall back to 5432, never improvise a role or database. Tests must remain infra-free behind a fake adapter that refuses production boot.
- **Cost:** every transition now pays a workflow round-trip; sub-second numbers are a dev-venue measurement to be taken at the build, never a production claim made here.
