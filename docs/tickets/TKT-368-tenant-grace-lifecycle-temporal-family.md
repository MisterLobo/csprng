<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-368 — Tenant grace-lifecycle Temporal consuming build (ADR-011a) (parent)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, database, security
- **Status:** draft
- **Responsible agent:** backend-lead (the dispatch pointer moves per child at dispatch)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); (pending) backend-lead (breakdown owner); (pending) implementers per child; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-16
- **Linked sessions:** `docs/sessions/2026-11-16.md`
- **Linked ADRs:** [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) (**accepted** 2026-11-14 — `:5`; re-affirmed by the user's 2026-11-16 instruction, carries no new flip) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) (accepted; `:246` carrier, `:255-257` HEAD edges reused) · [ADR-002](../adr/ADR-002-temporal-workflows.md) (accepted; `:41` `csprng-onboarding` namespace, `:26-29` history privacy) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) (accepted; D6 audit) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) (accepted; confirm seam D5/D6) · [ADR-030](../adr/ADR-030-notification-subsystem.md) (**reviewed, NOT accepted** — citation only; acceptance is the user's alone) · [ADR-004b](../adr/ADR-004b-tenant-admin-journey-perimeter.md) · [ADR-001](../adr/ADR-001-e2ee-key-hierarchy.md) (Posture O, `:108-109`) · [ADR-045](../adr/ADR-045-data-privacy-and-retention.md) (purge is not backup erasure, `:153`) · [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (`:292` sole Stripe webhook ingress) · [ADR-027](../adr/ADR-027-two-origins.md) (Half-1 `/onboarding/*` is B1-ops, never tenant-admin)
- **Linked tickets:** [TKT-049](TKT-049-tenant-journey-impl.md) (done — the durable-execution seam) · [TKT-087](TKT-087-temporal-namespace-stall.md) (in-progress — adjacent dependency, never widened into) · [TKT-316h](TKT-316h-saas-connect-subscriptions.md) (draft — the SaaS/confirm lane this family fires on) · TKT-365 family (catalogue sale-lane estate) · TKT-316g

> **Priority justification (P2).** The family gates marketplace-live for the first paying tenant — nothing behind it can serve a paying tenant end-to-end without the two-phase machine, the timers, and the notice carriers. It is enabling work on accepted decisions with a real blocking effect, not a broken-now defect; ordering only, never overrides ACs or the QA gate.

## Goal

One parent governs the **ADR-011a consuming build family**: the Temporal SDK swap and worker (ADR-011 §6; the named follow-up in `apps/core/internal/journey/provision_workflow.go`), the frozen-machine widening with its Go-first migration, the lifecycle sweep timers (T+30/T+60/T+90-request + notice anchors), the notice dispatch family (two disjoint series), the empty-tenant `pending_accept` reaper, and the `deleted` purge executor. The family is cut as **drafts only**; every child stays `draft` until the user dispatches it individually, after its own pre-flight review loop at one HEAD; nothing in this parent authorises a build, a migration, a dispatch, or any Status flip.

**Standing cut ruling (2026-11-16):** the user, in-session — verbatim: "accept ADR-011a and cut the relevant ticket family" — directed the relevant ticket family be cut. ADR-011a was already `accepted` at HEAD (user ruling 2026-11-14; the 2026-11-16 instruction re-affirms acceptance and carries **no new ADR flip**; acceptance is never dispatch). Recorded in `docs/sessions/2026-11-16.md`.

## User rulings binding (verbatim)

The 2026-11-14 packet values, recorded by the Supervisor at `docs/sessions/2026-11-14.md:266-277`, restated verbatim at [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) §Context (authoritative there):

- "A new state exists. The tenant lifecycle gains **one new state: `past_due`**, entered from `active` only … **The namespaces are separate and are never mapped onto each other.**"
- "Dwell T+0…T+30 … **T+30**: de-provision — compute quiesced, marketplace unservable; **data/schema/namespace/slug preserved** (dormant). **T+60**: `suspended → deleted` — the HEAD edge reused verbatim … **T+90**: purge floor — irreversible hard-destroy **only after operator sign-off recorded at this ADR's close** …" **[Superseded at the key-destroy step only, 2026-11-14 (user ruling, verbatim: "Posture O — escrow."): dual-control escrow-then-destroy per [ADR-001](../adr/ADR-001-e2ee-key-hierarchy.md) `:108-109`; everything else stands.]**
- "Notices — six, anchored:** T+0 · T+7 · T+15 · T+27 · T+57 · T+87 — via **transactional email + billing-surface banner** … **No SMS, no push, no IM** … **Notice copy is blocked** …"
- "T+0 anchor = the transition into `past_due`." — and, at the waiting_for_payment fold: **"T+0 = the dunning-exhaustion instant — never the first failed attempt."**
- "Reactivation preconditions (payment confirmation, always)" — three legs, three regimes (past_due self-serve; suspended payment + idempotent re-provision; deleted operator-assisted, no SLA; purge never).
- "**The journey/first-admin time-box inherits 7 calendar days (UTC)**" (option (b); D8 of the ADR — this family's timer constant inheritance lands with the consuming build / ADR-004b lane; one constant only).

The 2026-11-14 two-phase rulings (verbatim, ADR-011a §Context):

- "`wizard_in_progress` token reused across both the B1-wizard phase and the post-payment tenant-onboard wizard phase — same token; role/audience … discriminates, never a new value."
- "`pending_accept` carries its own timer (usually ~30 days) — longer than the grace window — and on expiry the tenant is purged immediately because no tenant-schema row carries any data yet."
- "No `invite_accepted` state; the machine goes `pending_accept → waiting_for_payment` straight."
- In-flight correction (binding, supersedes the original phrasing): "`waiting_for_payment` carries NO grace timer — the grace cycle anchors at `past_due` entry (dunning exhaustion, T+0) and nowhere else." **Total timers in the machine = two:** the `pending_accept` window; the `past_due` T+30/T+60/T+90 cycle.
- Notice-cadence ruling (verbatim): "between payment request and past due is platform-side notification cadence eg '1 day since payment requested: No answer'" — anchored at the payment-request event; cadence values are product's at dispatch; never numbered here.

The 2026-11-16 instruction (verbatim): "accept ADR-011a and cut the relevant ticket family" — re-affirms the 2026-11-14 acceptance; authorises this cut as **drafts only**; dispatch remains each child's own explicit user ruling.

## The dependency DAG

```
TKT-368a  Temporal SDK swap & worker (csprng-onboarding; register ExecuteProvisioningWorkflow)
TKT-368b  Machine widening + migration (constants; AllowedTransitions; CHECK DROP+re-ADD)
   │        368a and 368b are parallel lanes — neither gates the other's start
   ▼        (both must land before any timer/dispatch/reaper/purge leg fires)
TKT-368c  Lifecycle sweep timers (T+30 / T+60 / T+90 purge-REQUEST) + notice-anchor scheduling
TKT-368d  Notice dispatch family (past_due series + payment-request cadence series)
TKT-368e  Empty-tenant pending_accept reaper (ONE executor pass; empty tenants only, forever)
TKT-368f  Deleted-purge executor (D7 contract; key-destroy PERMANENTLY BLOCKED until D-Escrow-Window is ruled)
```

- Order constrains **start**, never close. Every arrow is fail-closed: a leg whose preconditions cannot be read or decided takes no edge, fires no destruction, and alerts.
- **368f's key-destroy step refuses fail-closed until `D-Escrow-Window` (N) is ruled** (owner product, co-owner security at destruction; trigger: the 368f dispatch). No number is invented anywhere in this family. The rest of 368f's contract is plannable; the key-destroy step is permanently inert until the ruling.
- **368d's notice bodies are legally uncertified** — the dispatch gate refuses empty/placeholder/uncertified bodies; no strings exist anywhere in this family by design.
- 368c schedules notice **anchors**; 368d **dispatches** — anchor ≠ dispatcher; neither may block the other's chain (a dead notice chain never freezes a timer).
- 368e and 368f never overlap: 368e reaches empty tenants only, forever (any artefact ever existing ⇒ permanent refusal); 368f is the non-empty/operator-signed-off path for `deleted` tenants.
- TKT-087 (Temporal namespace-registration stall, in-progress) is an **adjacent dependency** of 368a — named, never widened into, never fixed here.
- TKT-316h (draft) is the SaaS/confirm lane this family fires on; `D-Dunning-Cadence`, `D-First-Charge-Seam`, and `D-3` all bind to its dispatch.

## Sub-ticket map (one line each)

| Child | One-line goal | Status | Landing SHAs |
| ----- | ------------- | ------ | ------------ |
| [TKT-368a](TKT-368a-temporal-sdk-swap-and-worker.md) | Temporal SDK swap & worker — register a `workflow.Context`-typed wrapper workflow `ProvisioningWorkflow` as the `TenantProvisioning` workflow (SDK path), `csprng-onboarding` namespace; worker/client wiring, `tenant-provision-{tenants.id}` workflowID, `IDReusePolicy`, visibility-read compatibility for 368f; replaces `InProcessExecutor.Start` behind the invoke seam | open | (pending) |
| [TKT-368b](TKT-368b-lifecycle-machine-widening-migration.md) | Machine widening + Go-first migration — four persisted tokens (`pending`, `pending_accept`, `waiting_for_payment`, `past_due`), `AllowedTransitions` extension with fail-closed guards, additive `tenants_status_journey_chk` DROP + re-ADD in the same commit as the model; audit wiring at transition seams per D9 | draft | (pending) |
| [TKT-368c](TKT-368c-lifecycle-sweep-timers.md) | Lifecycle sweep timers — T+30 (`past_due → suspended` + de-provision), T+60 (`suspended → deleted`, HEAD edge verbatim), T+90 purge-**request** (never a timer-executed destroy), six notice-anchor schedulers (dispatch = 368d) | draft | (pending) |
| [TKT-368d](TKT-368d-notice-dispatch-family.md) | Notice dispatch family — the `past_due` six (T+0/T+7/T+15/T+27/T+57/T+87) + the `waiting_for_payment` payment-request cadence (day+1 first reminder; values product's at dispatch); ADR-030 email + billing-surface banner only; fail-closed dispatch; copy blocked — no strings anywhere | draft | (pending) |
| [TKT-368e](TKT-368e-empty-tenant-pending-accept-reaper.md) | Empty-tenant `pending_accept` reaper — expiry on the pending_accept window (number unruled); ONE executor pass (`DROP SCHEMA … CASCADE` + OpenBao namespace mount/key destruction dual-control + Temporal residue + Valkey flush + authz bindings + tenant row purged); empty tenants only, forever | draft | (pending) |
| [TKT-368f](TKT-368f-deleted-purge-executor.md) | `deleted` purge executor — the D7 contract in order, every step fail-closed: preconditions → pre-destruction → key-destroy (**blocked on `D-Escrow-Window`**) → `DROP SCHEMA … CASCADE` → public-schema cleanup → `purge_executed`; never on a timer alone — operator sign-off first | draft | (pending) |
| [TKT-368g](TKT-368g-adr049-temporal-carrier-build.md) | ADR-049 consuming build — the seventh child (added by user ruling 2026-11-20, verbatim "2"; re-cut of the retired standalone TKT-373): every D2 transition commits through a durable Temporal workflow in shared `csprng-onboarding`; combined `TransitionAndAudit` CAS+audit seam and `/complete` re-route retiring the D1 interim request-path status write; fail-closed refusal + one mask-only audit row; `JourneyStepCompleted` after commit; phased — HEAD-frozen edges first, rows 6–14 and 17/18 gated on the named sibling prerequisites and ruled vocabulary | draft | (pending) |

## Scope

- In scope (this parent): family framing, the DAG, the child map, family-wide invariants, the not-decided rows, the index rows (PM-owned), and this tracking table.
- Out of scope / non-goals (this parent): any build, any code, any migration, any dispatch, any AC tick; any change to ADR-011a (byte-frozen accepted at `:5`); any flip of any child's Status.
- **Family-wide IN:** the two-phase machine + its two timers + notices + reaper + purge leg, binding onto the accepted ADR-011a rulings — the machine, the timers, the notice discipline, the fail-closed order, the mask-only audit classes, the sign-off gate, the empty-tenant law.
- **Family-wide OUT (binding on every child):**
  - **No `apps/web` edits. No `apps/admin`/`apps/ops` edits.** Half-1 `/onboarding/*` is B1-ops (ADR-027), never tenant-admin; no surface work rides this family.
  - **No payment-window/payment-gate changes of any kind** — the untracked three-layer bypass at `apps/core/internal/journey/payment*.go` is OUT and may never be normalised, absorbed, reverted, or committed by this family.
  - **No Stripe artefact change** — no product/price/webhook-endpoint/account mutation anywhere; `/api/v1/webhooks/stripe/<whp_uuid>` (ADR-039 `:292`) remains the only ingress and this family adds no ingress.
  - **No notice copy** — legally uncertified; the dispatch gate refuses empty/placeholder bodies; no strings anywhere in the family.
  - **No `invite_accepted` / `admin_wizard_in_progress` / minted `complete`** — ever; `complete` stays an alias for `active`; the `wizard_in_progress` token is reused across both phases, role/audience discriminates.
  - **No `apps/core` behaviour beyond the ADRs' pins** — nothing rides "while we're here".
  - **No enum for amounts**; no app required for timers/notices beyond the ADRs' named carriers (ADR-030 email + banner; journey workflow).
- **Interfaces between children:** 368b produces the widened machine + persisted vocabulary consumed read-only by 368c/368d/368e/368f; 368a produces the Temporal wiring consumed by 368c (timers), 368e (residue sweep) and 368f (visibility precondition read); 368c emits the purge-request that 368f consumes after operator sign-off; 368d consumes 368c's anchor schedule and never feeds back into state. No child builds "because the parent said so" — each carries its own lane and close bar.

<!-- SCOPE BOUNDARY RULE satisfied: this parent consumes ADR-011a (accepted; the contract) and produces only the family map + index rows; the boundary between parent and children is one lane / one close bar each. -->

## Not-decided rows (owners + triggers — never "later" without owner)

| ID | Row | Owner | Trigger |
| --- | --- | ----- | ------- |
| D-First-Charge-Seam | First-charge seam carrier binding (getTenant read vs dedicated reconcile seam; where the confirm watch binds). Until it lands, corroboration status changes nothing — state remains `waiting_for_payment` | backend-lead | the consuming build pre-flight |
| D-Dunning-Cadence | Stripe dunning cadence — never invented; Stripe-default at dispatch unless product rules otherwise | product + backend-lead | the consuming build dispatch |
| D-Pending-Accept-Window | The `pending_accept` window value (~30 days, usually; number unruled) | product + B1 lane | the 368e dispatch |
| D-Phase2-Resume-TTL | Phase-2 resume TTL for an interrupted `/tenant-onboard/*` walk | product (onboarding-admin lane) | the onboarding-admin lane ruling at the consuming build |
| D-Sales-Minting-Gate | The sales-led minting gate and any `pending`-window time-box (D-Sales-Window bound here — one row) | product + B1 lane | the sales-led track cut |
| D-Escrow-Window | **The escrow window N** — key-destroy refuses fail-closed until ruled; **permanently blocks 368f's key-destroy step** | product (co-owner security at destruction) | the 368f dispatch |
| D-Audit-Growth | Refusal-count threshold that pages the operator on unbounded purge re-requests — never invented | backend-lead | the 368c/368f dispatch |
| D-Dunning-Cadence (confirmed) | Stripe-default at dispatch unless product rules otherwise; restated here so no lane assumes a cadence | product + backend-lead | the consuming build dispatch |
| D-6 | The widening migration's number — **land-time only** (D4 of ADR-011a); never pinned at cut, at this parent's writing, or in any child | database-lead (chain) + backend-dev | the 368b dispatch |
| D-2 | The deleted-restore landing state and operator procedure (which edge re-enters service; the runbook; who may sign) | product + backend-lead + security | first restore rehearsal or the consuming build's design pass |
| D-3 | The renewal-side confirm invocation the `active → past_due` trigger binds, and its refusal-class mapping | backend-lead + product | TKT-316h dispatch + the consuming build's contract pass |
| D-5 | TKT-316h dispatch / the SaaS lane — the confirm seam this lifecycle fires on | **user** (dispatch ruling) | the user's TKT-316h dispatch ruling |
| D-7 | ADR-030 acceptance — carrier re-binds at acceptance; anchors and fail-closed dispatch survive any re-bind | **user** (acceptance) | the ADR-030 acceptance act |
| FD-Rehearsal | First purge rehearsal on the dev venue — fail-closed reads never run are paper controls | backend-lead | before the first production purge dispatch |
| phase-2 completion carrier | Which POST the phase-2 wizard fires; where the confirm watch binds — named at the consuming build, never invented | backend-lead + the onboarding-admin lane | the 368b/consuming build pre-flight |
| `pending` window | No dwell pinned on `pending` (D11 (ii)); any window lands via D-Sales-Minting-Gate by amendment | product + B1 lane | the sales-led track cut |

## Verify at dispatch (all `verify`-tagged)

1. HEAD drift at each child's own dispatch (this family was cut at `2db94b6c`; ADR-011a at `:5`) — every cited file:line re-measured by the dispatching lane.
2. The migration head at 368b's dispatch (`ls apps/core/migrations | tail` — tip was `000051_plan_manifest` at cut; `000048` reserved by TKT-316h; **no number is pinned**).
3. Whether `go.temporal.io/sdk` (present at cut — `apps/core/go.mod:27`, v1.49.0) needs a version bump for the worker wiring — measured at 368a's dispatch, never assumed.
4. The pre-flight halves per child (security ∪ backend-lead; database-lead co-owner where marked) **before any dispatch flip**; both ACCEPT at one HEAD; then the user's dispatch ruling; then `draft → open`.
5. TKT-316h dispatch status (D-5) — every confirm-seam binding in this family is inert until it lands.
6. ADR-030 acceptance status (D-7) at 368d's dispatch — the email carrier re-binds if acceptance changes it.
7. The six/seven not-decided rows above — each re-read at its own dispatch trigger, never carried forward silently.

## Honesty bars (binding on this family)

- ADR-011a **accepted** (`:5`) ≠ build authorised. Every child stays `draft`; no dispatch is implied by numbering, ordering, lettering, or index rows.
- No AC is ticked anywhere at cut; ACs tick only at each child's own close.
- No migration is numbered at cut; `000048` stays reserved by TKT-316h; the number lands at 368b's land time only.
- No notice copy exists or may ship; the dispatch gate refuses empty/placeholder bodies; copy is blocked on legal (D-1 of ADR-011a).
- No `apps/core`, `apps/web`, `apps/admin`, `apps/ops`, or migration file is edited or staged by this cut — docs only.
- The `apps/core/internal/journey/payment*.go` three-layer bypass is untouched; this family never absorbs it.
- `gate-adr-review-integrity` is not implicated — no ADR is edited by this cut; ADR-030 stays `reviewed`; ADR-011a stays `accepted` with its 2026-11-14 Status line unchanged.
- No purge, sweep, reaper, or notice has executed anywhere; nothing is deployed; the market gate is not live.
- The `TKT-365f` cut discipline applies: gates green (doc-integrity REGRESSION=0; uniqueness PASS), decision-log tables contiguous, no placeholders in Verify/Audit, index rows `draft`.

## Implementation details

- This parent commits to **nothing** beyond the DAG, the child map, the gates, the not-decided rows, and the NOT-cut list. The children carry the technical pins; a pin that lives in a child is never restated here as binding.
- **Shared family invariants (every child restates its own applicable subset in its own Scope/Honesty sections):** ADR-011a's pins bind every child — exactly two timers in the machine (`pending_accept` window; `past_due` T+30/T+60/T+90); `waiting_for_payment` carries NO grace timer; webhooks corroborate, never flip; confirm/pull seams decide; indeterminate/unreadable ⇒ refuse + alert + audit; mask-only (`tenant_id, class, effect, verdict`) audit rows; slug reserved forever; `complete` stays an alias; no `invite_accepted`/`admin_wizard_in_progress`; copy legally uncertified — no strings anywhere; channels closed (ADR-030 email + billing-surface banner only); notices never block timers, never flip state; empty-tenant law (368e) and the T+90 sign-off gate (368f) never overlap.
- **Interfaces between children:** 368a → the Temporal substrate (worker/client/visibility read) consumed by 368c (timers run on it), 368e (residue sweep), 368f (precondition visibility read); 368b → the widened machine (constants/map/CHECK) consumed read-only by 368c/368d/368e/368f; 368c → the six notice-anchor facts + the T+90 `purge_request` block consumed by 368d (dispatch) and 368f (execution after sign-off); 368d consumes 368c's anchors and produces nothing consumed back; 368e and 368f are disjoint legs (empty vs non-empty `pending_accept`/`deleted`), sharing only the fail-closed order and the `purge_executed` audit class. Nothing is built "because the parent said so".
- **Index shape (PM-owned):** the README block carries the parent row (P2) plus the six child rows (P3), same commit as (or immediately after) the ticket cuts; statuses unchanged until a user dispatch ruling per child.
- **The phase-2 `wizard_in_progress` completion carrier is named at the consuming build (368b's pre-flight), never here and never invented.**
- **`D-Escrow-Window` (N) permanently blocks 368f's key-destroy step** until product (co-owner security at destruction) rules N at 368f's dispatch; until then the step refuses fail-closed and the rest of 368f's contract remains plannable and testable — never executed.

## Plan

1. Cut children TKT-368a–368f (this sitting; each child's commit carries `Refs:` naming its ticket — or the single family-cut commit under the sanctioned `Gate-Override`).
2. Mirror the family in `docs/tickets/README.md` — one block: parent row (P2) + six child rows (P3), all `draft`.
3. Session section appended (`docs/sessions/2026-11-16.md`, owner project-manager), stamped with the exact local clock.
4. On any user dispatch ruling for a child: pre-flight runs FIRST (both read-only halves, every AC bar, fix→re-review, hard cap 10 passes); the child flips `draft → open` only on ACCEPT at one HEAD plus the user's ruling.
5. QA per child at its own dispatch: scoped suites + coverage ≥60% new logic; `go vet ./...`; staticcheck SA1019; **team-lead code review, seven criteria, `A` floor**, filed in the child's `## Audit`; doc-integrity gate (FINAL, read-only) exit 0.
6. Lead close-out per child (owner: the child's team lead): ACs ticked with evidence, SHAs in `## Audit`, `Status` flip in the close commit; the parent closes last.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-16 | **Cut the TKT-368 family — parent + six children — as drafts only, under the user's 2026-11-16 instruction verbatim ("accept ADR-011a and cut the relevant ticket family")** | The user directed the cut of the relevant ticket family for the accepted ADR-011a; ADR-011a was already accepted (2026-11-14, `:5`), so this cut re-affirms acceptance (no flip, no new acceptance act) and produces only drafts. Lettered children under one parent preserve shared framing (DAG, rulings, NOT-cut) without merging lanes or close bars; the TKT-365 precedent is the shape. P2 for the parent (gates marketplace-live), P3 per child (enabling work on an accepted decision). | Cutting nothing (rejected: the user ruled the cut); a single mega-ticket (rejected: six lanes/six close bars; unreviewable); children numbered 369+ as standalone tickets (rejected: the family framing and the DAG need one binding home); cutting as `open` (rejected: pre-flight owed per child; dispatch is the user's act). |
| 2026-11-16 | **No ticket in this family is dispatched by this cut; ADR-011a's acceptance is not dispatch; each child flips `draft → open` only after its own pre-flight ACCEPT at one HEAD plus the user's explicit dispatch ruling at that HEAD** | The standing draft→open rule (user directive 2026-11-14, standing) and the 2026-11-16 instruction itself authorise the cut, never the build; acceptance of ADR-011a (2026-11-14) re-affirmed by the instruction authorises nothing operationally. The purge leg additionally refuses at the key-destroy step until `D-Escrow-Window` is ruled. | Treating the instruction as family-wide dispatch (rejected: the user said "cut", never "build"; the session record says so); pre-ticking ACs or pre-wiring gates "to save a pass" (rejected: the QA gate is binding; pre-work without dispatch is scope theft from the lane). |
| 2026-11-16 | **`waiting_for_payment` carries NO grace timer; exactly two timers exist in the machine; exit (a) re-pointed to phase-2 `wizard_in_progress`; the direct `→active` edge is superseded** | The 2026-11-14 in-flight correction (binding) and the two-phase fold: T+0 anchors at dunning exhaustion only; `waiting_for_payment` dwells exactly as long as Stripe's dunning cycle; exit (a) is a captured first payment ≥ 0 advancing the machine to phase 2, never to `active`. This family's children inherit these pins verbatim — 368c builds exactly two timers; 368b widens the machine with exactly the D3/D11 edge set; 368d anchors the second (independent, payment-request) series off the payment-request event. | A grace timer on `waiting_for_payment` (rejected by the in-flight correction verbatim); `waiting_for_payment → active` (rejected by the two-phase fold — exit (a) re-pointed); a third timer for the notice-cadence series (rejected: cadences are anchored schedules, not lifecycle clocks — the machine carries exactly two timers). |
| 2026-11-16 | **No migration number is pinned anywhere in this family; 368b lands the widening at land-time only; `000048` remains reserved by the TKT-316h draft** | ADR-011a D4's land-time discipline; the brief measured `000051` as tip at cut; `000048` pre-allocated by the in-flight TKT-316h draft; pinning a number at cut would silently race both. | Pinning `000052` at cut (rejected: land-time assignment is binding; any number pinned now is wrong by construction); reusing `000006` in place (rejected: additive DROP + re-ADD only, same Go-first commit as the model). |
| 2026-11-16 | **TKT-087 is an adjacent dependency of 368a and is never widened into; the `apps/core/internal/journey/payment*.go` three-layer bypass is OUT of every child** | TKT-087 is a separate lane's in-progress stall (Temporal namespace registration); the payment bypass is an untracked three-layer change owned by no lane here. Both are named so no agent absorbs either by reflex. | Fixing TKT-087 inside 368a (rejected: scope creep across lanes; 368a must fail-closed if the namespace stall persists); normalising the bypass (rejected: it may never be normalised by this family). |
| 2026-11-20 | **Family count amended BY ADDITION to seven children: TKT-368g added as the ADR-049 carrier build (re-cut of the retired standalone TKT-373) by the user's explicit ruling (verbatim "2"); AC2's literal six-child glob `TKT-368[abcdef]` and the six-child counts echoed in AC3/AC10 are superseded by this addition, their bytes retained** | The user ruled that the accepted ADR-049 consuming build be re-cut under this family rather than left standalone, because TKT-373 duplicated the family's carrier territory. A seventh child changes the family count from six to seven, so this row and the sub-ticket map's new `368g` row are the by-addition amendment; AC2's landed glob byte is retained (it still matches a–f and now coexists with 368g by amendment), as are the six-child counts in AC3/AC10 — rewriting a landed AC would erase the cut's evidence and violate append-only decision-log discipline. TKT-368g stays `draft`; no dispatch, AC tick or ADR edit is implied. | Editing AC2/AC3/AC10 in place to seven (rejected — by-addition only; retain the landed bytes); leaving the ADR-049 build as standalone TKT-373 (rejected — the user's "2" ruling); creating a second family (rejected — the prerequisites a/b/c/e/f already live here). |

## Acceptance criteria

- [ ] **AC1 — Family exists with the standing cut ruling recorded.** Pass bar: this file + `docs/sessions/2026-11-16.md` both name the 2026-11-16 instruction verbatim; `git log --oneline -- docs/tickets/TKT-368-tenant-grace-lifecycle-temporal-family.md` shows the cut commit(s).
- [ ] **AC2 — All six children exist and stay `Status: draft`.** Pass bar: `ls docs/tickets/TKT-368[abcdef]-*.md` ⇒ six files; each carries `- **Status:** draft`, the structure comment, and a `Parent:` reference; `node scripts/gate-ticket-uniqueness.mjs` ⇒ exit 0.
- [ ] **AC3 — The DAG is recorded here and echoed per child.** Pass bar: each child's Background names its predecessors and the both-must-precede rule; `grep -l 'dependency DAG\|DAG' docs/tickets/TKT-368[abcdef]-*.md` ⇒ six files.
- [ ] **AC4 — Not-decided rows carry owners + triggers and none is asserted decided.** Pass bar: each row in the table above appears with a named owner and a trigger; `grep -in -E 'D-Escrow-Window|D-Pending-Accept-Window|D-First-Charge-Seam|D-Dunning-Cadence|D-Audit-Growth|D-Phase2-Resume-TTL|D-Sales-Minting-Gate' docs/tickets/TKT-368*.md` shows only owner/trigger statements, zero decided values.
- [ ] **AC5 — Index block landed.** `docs/tickets/README.md` carries the parent row (P2) plus six child rows (P3), all `draft`. Pass bar: `grep -n 'TKT-368' docs/tickets/README.md` shows seven rows; `node scripts/gate-ticket-uniqueness.mjs` ⇒ exit 0.
- [ ] **AC6 — No dispatch implied; ADR-011a carries no new flip.** Pass bar: `grep -n 'Status' docs/adr/ADR-011a-tenant-grace-lifecycle.md | head -1` ⇒ the 2026-11-14 `accepted (user, 2026-11-14 …)` line unchanged; `grep -l '\- \[x\]' docs/tickets/TKT-368*.md` ⇒ zero hits.
- [ ] **AC7 — Gates exit 0 at every commit of this cut.** `node scripts/gate-doc-integrity.mjs` ⇒ exit 0 (REGRESSION=0); uniqueness ⇒ exit 0; scope-clarity `--staged` ⇒ exit 0; session gates (order/future/filename) ⇒ exit 0. Pasted in `## Verification` when the cut completes.
- [ ] **AC8 — Nothing under the frozen lanes moved.** Pass bar: the cut's diff touches only `docs/tickets/TKT-368*.md`, `docs/tickets/README.md`, `docs/sessions/2026-11-16.md`; `git diff --stat` over `apps/` ⇒ empty for this cut.
- [ ] **AC9 — The `waiting_for_payment` no-timer pin and the two-timer machine are restated in every child that touches the machine or timers.** Pass bar: `grep -l 'NO grace timer' docs/tickets/TKT-368[bcdef]-*.md` ⇒ five files (368a carries it as context).
- [ ] **AC10 — The parent closes last.** This box may be ticked only by the closer with all six children `done` or recorded `closed` with a reason; the sub-ticket map carries the closing SHAs.

## AC waivers

None — draft family; no AC is ticked.

## Verify at dispatch

1. Every HEAD anchor at each child's own dispatch (cut at `2db94b6c`).
2. The migration head and `000048` reservation status at 368b's dispatch.
3. Whether any child needs splitting further (one lane/one close bar) at its own pre-flight — pre-flight measures, never assumes.
4. The `D-Escrow-Window` ruling at 368f's dispatch — without it the key-destroy step cannot execute at all.
5. The three-layer payment bypass remains untracked and untouched — any absorption attempt is a stop-and-escalate.

## Verification

Owed at close; nothing has been run yet (draft — no implementation exists). Commands owed in gate order for this parent's own close: doc-integrity, uniqueness, scope-clarity `--staged`. Children carry their own suites.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: children green | owed; parent closes last |
| (pending) | (pending) | Static gate: not applicable to this docs parent beyond the gates | owed |
| (pending) | (pending) | **Code review (QA stage) — not applicable (docs parent); children carry their own A-floor reviews** | owed per child |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed; exit 0 |
| (pending) | (pending) | Close verdict + commits | owed; `Status` flips only with all children closed |

## Files touched (TKT-368)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-368-tenant-grace-lifecycle-temporal-family.md` | family cut | cut commit |
| `docs/tickets/TKT-368a-temporal-sdk-swap-and-worker.md` | child cut | cut commit |
| `docs/tickets/TKT-368b-lifecycle-machine-widening-migration.md` | child cut | cut commit |
| `docs/tickets/TKT-368c-lifecycle-sweep-timers.md` | child cut | cut commit |
| `docs/tickets/TKT-368d-notice-dispatch-family.md` | child cut | cut commit |
| `docs/tickets/TKT-368e-empty-tenant-pending-accept-reaper.md` | child cut | cut commit |
| `docs/tickets/TKT-368f-deleted-purge-executor.md` | child cut | cut commit |
| `docs/tickets/README.md` | family block | cut commit |
| `docs/sessions/2026-11-16.md` | session section | session commit |

## Risks / open questions

- **R1 — The user dispatches out of DAG order.** The children name their gates; a user ruling a different order is the gate — recorded, never argued in place.
- **R2 — Pre-flight rejects a child at pass ≤10.** Per the standing rule the child is folded or, at pass 10, closed permanently with reasoning; the parent's map is updated by the closer in the same pass.
- **R3 — `D-Escrow-Window` is never ruled.** 368f's key-destroy step stays permanently inert (fail-closed); the rest of the purge contract can land and remain blocked at that one step — that is the designed end state, not a defect.
- **R4 — TKT-316h never dispatches.** Every confirm-seam binding in this family (368c's T+0 anchor, 368d's cadence culmination, the `active → past_due` edge) is inert until it lands; the family remains honestly blocked, never improvised around.
- **R5 — Shared-tree interleave.** `docs/tickets/README.md` and this file are hot paths; explicit pathspec staging only; interleaves escalate to the Supervisor, never resolve by revert.
- **R6 — ADR-030 changes at acceptance.** The email carrier re-binds; anchors and fail-closed dispatch survive (D6 of ADR-011a); 368d re-reads at its dispatch.

## Honesty constraints (restated from the cut — binding on this family)

- ADR-011a accepted ≠ build authorised; every child stays `draft` until its own pre-flight ACCEPT plus the user's dispatch ruling.
- No AC is ticked at cut; ticks happen only in each child's dispatched QA/close sequence.
- No migration number is pinned anywhere; `000048` stays reserved by TKT-316h.
- No notice copy exists; the dispatch gate refuses empty/placeholder bodies; legal certification is owed before any body ships.
- No `apps/core` or non-docs path is edited by this cut; the payment-gate bypass is never touched.
- Every `verify`-tagged row is unproven until its owner/trigger discharges it; silence is never consent.

## Refs

- [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) · [ADR-002](../adr/ADR-002-temporal-workflows.md) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) · [ADR-030](../adr/ADR-030-notification-subsystem.md) (reviewed-only) · [ADR-004b](../adr/ADR-004b-tenant-admin-journey-perimeter.md) · [ADR-001](../adr/ADR-001-e2ee-key-hierarchy.md) · [ADR-045](../adr/ADR-045-data-privacy-and-retention.md) · [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) · [ADR-027](../adr/ADR-027-two-origins.md) · [TKT-049](TKT-049-tenant-journey-impl.md) · [TKT-087](TKT-087-temporal-namespace-stall.md) · [TKT-316h](TKT-316h-saas-connect-subscriptions.md) · [TKT-365](TKT-365-platform-stripe-catalog-family.md) (family-shape precedent) · `docs/sessions/2026-11-16.md` · `docs/tickets/README.md` · `apps/core/internal/journey/contracts_draft.go:70-76` · `apps/core/internal/journey/provision_workflow.go` · `apps/core/internal/journey/provision_workflow_executor.go` · `apps/core/migrations/000006_tenant_journey_checks.up.sql:82-99` · `apps/core/migrations/000019_platform_audit_log.up.sql:26`
