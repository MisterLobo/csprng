<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-049: The tenant journey executes its state transitions on Temporal — the transition-carrier ruling

- **Status:** draft
- **Tags:** architecture, backend, security
- **Date:** 2026-11-16
- **Linked ticket:** none at cut — the consuming build lane is cut, if ever, after acceptance by the user's explicit ruling (see Deferred rows). This ADR is design-only; no dispatch is implied by it or by anything it links.
- **Author:** Supervisor (2026-11-16 session) · **Reviewers:** architect (the structural carrier binding — a fresh ADR spanning three parents, not a lettered sibling) · `backend-lead` (the buildable half — executor contract, CAS carrier, test surface) · `security` (the fail-closed half — refusal paths, audit rows, PII-in-history barrier). The author may not grade its own halves; no agent sets `Status: accepted`.

<!-- ADR STRUCTURE (user directive 2026-10-02): purpose + audience required; spine Context → Decision → Alternatives → Consequences → References (+ Deferred). Review loop + rubric per docs/adr/README.md. -->

## Purpose

Three accepted documents each hold one piece of the tenant onboarding lifecycle and none binds them to one durable execution carrier: **ADR-011** (accepted) froze the tenant lifecycle FSM (`wizard_in_progress → provisioning → active → suspended → deleted`) and sketched the `TenantProvisioning` Temporal workflow; **ADR-011a** (accepted 2026-11-14) extends that machine with the two-phase legs (`pending → wizard_in_progress → provisioning → pending_accept → waiting_for_payment → wizard_in_progress → active`) and pins every lifecycle timer to a journey workflow that at HEAD has no Temporal binding at all; **ADR-041** (accepted) defines the tenant-admin lane's transport — browser → `apps/ops` → core — and its sibling **ADR-041d** pins the universal projection, naming Temporal "the engine of provisioning only; Coexist; not redundant." This ADR decides, once, over a combined transition table composed from those accepted refs: **every transition of the tenant journey, including the Half-2 payment-gate legs, executes as a durable Temporal workflow in the shared `csprng-onboarding` namespace — never as a bare synchronous write from the request path.** Why now: the payment-gate leg (`waiting_for_payment`) exists nowhere in HEAD bytes, and without this ruling the corpus forks into three incompatible carrier stories before the first Half-2 build ticket cuts.

## Audience

- **architect:** owns the cross-parent carrier binding — spans ADR-002 (engine), ADR-011/ADR-011a (the frozen-and-extended machine), ADR-041/ADR-041d (the tenant-admin transport and projection), ADR-012a (the payment-gate confirmation seam). Reviews the per-edge corroboration laws for reachability.
- **backend-lead:** owns the buildable half — `provision_workflow*.go`, the `contracts_test` guards, the CAS writer on `tenants.status`, the refusal-class surface through `TenantJourneyService`/`getStatus`. Decision-log rulings on any express-only gap land here before re-review.
- **security:** owns the fail-closed half — zero-writes on refusals, the `invalid_transition` class, one mask-only audit row per transition AND per refusal (D9 invariant), opaque-envelope history barrier, engine-down refusal path with the ADR-041 D6 recovery affordance.
- **backend-dev (build lane, not dispatched here):** implements only after the user's acceptance and explicit dispatch of a consuming ticket named in Deferred.
- **product (owner of two dwell values, ruling them nowhere here):** the `pending_accept` window (~30 days, per ADR-011a) and the platform-side `waiting_for_payment` notice cadence — cadence values are product's at the consuming build, never invented here.
- **project-manager:** owns the README index row on cut (added in this same commit) and the dispatch bookkeeping on acceptance.

## Context

HEAD measurements (file:line, re-verified at this cut 2026-11-16; the consuming build re-measures them at its dispatch, never inherited):

- The frozen FSM — type `TenantStatus` (`apps/core/internal/journey/contracts_draft.go:40-66`) and `AllowedTransitions` (`:70-76`): `wizard_in_progress → provisioning | abandoned`; `provisioning → active | provisioning_failed`; `active ↔ suspended`, `→ deleted`; `provisioning_failed → provisioning`. Wire mirror `TENANT_STATUS_UNSPECIFIED = 0` … `ABANDONED = 7` (`proto/csprng/tenant/v1/tenant.proto:100-109`). `StatusWizardInProgress=1` … total seven members (`contracts_draft.go:46,49,51,54,57,60,65`). Envelope recorded before this cut: `docs/adr/ADR-041d:44`.
- ADR-011 (accepted) — state map as printed at `:246-258`; `provisioning_failed` retry; `active ↔ suspended`, `suspended → deleted` reused verbatim; `Abandoned` reap constants; the §6 sketch `ProvisionTenantWorkflow(ctx workflow.Context, req ProvisionTenantRequest)` (`:181-207`) with per-activity exponential backoff, `if_not_registered (tctl)` steps; §4 DDL sketch. Parent is byte-frozen; this cut edits nothing there.
- ADR-011a (accepted 2026-11-14) — extends the machine with `past_due`, `waiting_for_payment`, `pending`, `pending_accept`; full transition table at `:150-171` (the binding edge list this ADR carries — quoted at decision rows below — never redefined); `T+0` anchors and two timers (`pending_accept` ~30d; `past_due` T+30/T+60/T+90); D3 carrier filings (`contracts_draft.go:70-76` widen at the consuming build); D6 "one lifecycle, one carrier" — no new table, no parallel state column, no event-sourced shadow; D9 one audit row per transition and per refusal; D7 all lifecycle timers owned by the journey workflow in the shared `csprng-onboarding` namespace (never cron, never the webhook lane, never a per-tenant goroutine); history privacy (opaque envelopes, ADR-002 `:26-29`).
- ADR-041 (accepted 2026-11-12) — tenant-admin journey transport: browser → `apps/ops` (cookie session, CSRF, attribution; never direct to core) → core gRPC (`:50051`, `TenantJourneyService`); D3 paired-discriminant `getTenant(slug)` scoping `:55-71`; D6 fail-closed + the 401-recovery affordance `:101-118`; D9 `:121-155` (mandatory payment step at `:147`; no wizard-state store, `:153`); D13 `:213-227` (admin surface never calls the gateway); Enforcement `:296-304`; Deferred `:306-336`. Byte-frozen by this cut.
- ADR-041d (reviewed, 2026-11-14, two ACCEPTs @ same HEAD) — the universal `JourneyStatus` projection; its Temporal clause "the engine of provisioning only; Coexist; not redundant" (`:262`) stands **by disagreement-by-addition here: this ADR rules the execution carrier; ADR-041d remains valid as the projection**. ADR-041d's D2 mapping seam is the natural audit+projection point once committed transitions land through the workflow.
- ADR-012a (accepted) — the payment-gate confirmation discipline: `patchTenant(slug, { plan })` admits only on the confirm attach/swap seam's confirmation (`docs/adr/ADR-012a:90-104`; the price-object `metadata.plan_key` sanity check at the `TKT-316h` attach/swap seam); the tenant-admin market lane's payment step rides it. ADR-001 binding: CAS patterns never invent their own sentinel from untrusted claims.
- ADR-004a (accepted 2026-11-14) — `(role, stage)` routing discriminant (D9 `:258`); D3 routing `:171-188`. ADR-004b (accepted 2026-11-14) — the admittance window `{wizard_in_progress, provisioning}` (`:81,:83`). ADR-012's D6 mask-only tuple discipline (`:83`) — carried for every audit row this carrier writes.
- Code at HEAD: the in-process executor lives at `apps/core/internal/journey/provision_workflow.go` — Temporal ships only behind a seam (`provision_seam.go:1-50`; "Slice B injects the Temporal wiring"); workflowID-dedup and retry policy pinned once at `:104-177, :232, :361` per ADR-011 §6. TKT-368a (draft, unapproved) names the SDK swap (`go.temporal.io/sdk v1.49.0` already in `go.mod`); the two-phase Half-2 code (`pending`, `pending_accept`, `waiting_for_payment`) **appears nowhere in the tracked tree** (ADR-011a re-measured 2026-11-14; this cut re-verified: `git grep -in -E 'waiting_for_payment|pending_accept'` over the tree → zero matches).
- Observable consequence at HEAD: no committed tenant-onboarding transition outside `provisioning` has any durable writer; the Half-2 payment-gate path cannot exist yet; the tenant-admin market journey (`/tenant-onboard/*`) can render but cannot durably advance the record through the gate — the corpus holds the rules and no carrier.

## Decision

Numbered sub-decisions. Dwell anchors, timer values, and signal names are **never
pinned here** — they stay with ADR-011a/product and the consuming build; anything not named as decisive is Deferred.

- **D1 — Common transition carrier (the ruling).** Every transition of the tenant lifecycle machine named in D2 — and no other transitions — executes inside a durable Temporal workflow whose executor lives under `apps/core/internal/journey/provision_workflow*.go` (and its Small-Fleet siblings, e.g. the reaper/purge carriers, ridden per ADR-011a). The request path remains the entry carrier (browser → ops → core over cookie session + gRPC), but effecting a named transition requires the handler to enqueue/signal the workflow and await or bound-poll its terminal class; a direct write of `tenants.status` from the request path is a refusal-class defect and is forbidden. Booking keeps ADR-007/ADR-002 saga ownership and is **not** re-ruled by this ADR.
- **D2 — The pinned transition table (combined from accepted refs; exact; no extensions).** The tenant lifecycle machine at this ADR carries exactly these edges. Rows are copied verbatim from the accepted refs — nothing added, nothing re-ordered; no accepted byte of ADR-011 rewritten. The Half-1 (B1 wizard) path is the HEAD-frozen one; the Half-2 (market/first-admin) path is the ADR-011a two-phase extension. Both halves ride the same carrier.

| # | Edge | Class | Law (corroboration) | Audit |
|---|------|-------|--------------------|-------|
| 1 | `pending → wizard_in_progress` | new (ADR-011a D11/D3) | At the first save / step-1 wizard dispatch only — B1 out-of-band mint (sales-led, B1 persona creates the row) or in-app onboarding row open; **one row, never a second**; any other source refused | one row |
| 2 | `wizard_in_progress → provisioning` | **HEAD, frozen** (`contracts_draft.go:70-76`; ADR-011 `:246,:250,:256`) | Half-1 B1 wizard completion | one row |
| 3 | `wizard_in_progress → abandoned` | **HEAD, frozen** | Wizard terminal; slug reap class only here | one row |
| 4 | `provisioning → provisioning_failed` | **HEAD, frozen** | Failure of a provisioning step; retryable | one row |
| 5 | `provisioning_failed → provisioning` | **HEAD, frozen** | The retry edge; same workflow re-entered (workflowID dedup) | one row |
| 6 | `provisioning → pending_accept` | new (ADR-011a D11) | **The only source edge into `pending_accept`** — provisioning completing (wizard-completed journey). Any other source refused fail-closed. Supersedes the premature `provisioning → waiting_for_payment` edge | one row |
| 7 | `pending_accept → waiting_for_payment` | new (ADR-011a D11) | **Invite-accept fact only** — the ephemeral first-admin consumes the B1-issued invite; binding on the accept event lives at the enrollment lane, never re-encoded here. **No `invite_accepted` state exists or may be minted** | one row |
| 8 | `waiting_for_payment → wizard_in_progress` (phase 2) | new (ADR-011a D11) | Exit (a) — first captured payment ≥ 0 at the tenant-SaaS subscription seam (confirm/pull, corroborated by `invoice.*` ingress per the D2 corroboration law); **phase 2 of the shared token — same value; role/audience discriminates (ephemeral first-admin binding / `b2.org_admin` per ADR-004a D9 `:258`); never a new wire value**; undecidable ⇒ refuse, remain `waiting_for_payment` | one row |
| 9 | `waiting_for_payment → past_due` | new (ADR-011a D11) | Exit (b) — **dunning exhaustion only** (final-class `invoice.payment_failed`); never the first failed attempt; undecidable ⇒ refuse, remain `waiting_for_payment` | one row |
| 10 | `wizard_in_progress → active` (phase 2) | new (ADR-011a D11) | Phase-2 market-lane wizard completion; the *exact* completion carrier (which op the wizard fires) is named at the consuming build — never invented at this cut | one row |
| 11 | `provisioning → active` | **HEAD, frozen** | Half-1 (B1 founder) path only — unchanged by anything here; market-lane Half-2 activation is rows 6–10, never this edge | one row |
| 12 | `active → past_due` | new (ADR-011a D2) | Only at the confirm attach/swap seam's failure surface at the transition (ADR-012a `:90-104` discipline); **undecidable ⇒ refuse + alert + audit** | one row |
| 13 | `past_due → active` | new (ADR-011a D5) | Payment confirmed at the attach/swap confirm seam; retry classes unchanged | one row |
| 14 | `past_due → suspended` | new (ADR-011a D1) | **T+30 sweep only** | one row |
| 15 | `suspended → active` | **HEAD, reused** (ADR-011 `:255`) | HEAD edge, **preconditions strengthened, not redefined**: payment confirmation **plus** idempotent re-provision (namespace/schema/mount/prefix, ADR-011 `:181-217`), slug and tenant id unchanged | one row |
| 16 | `suspended → deleted` | **HEAD, reused verbatim** (ADR-011 `:256`) | reused without redefinition | one row |
| 17 | `deleted → (restore)` | new (ADR-011a D5) | **Operator-assisted only** — payment confirmed; purge not started; workflow-terminal && schema-exists && key-material-exists (all fail-closed; any unreadable ⇒ refuse) | one row |
| 18 | `deleted → purge` | new (ADR-011a D7) | Dual-control, escrow-then-destroy per ADR-001; operator sign-off; **never at an automated timer alone**; no edge back | one row |

**No other edges exist.** `past_due → deleted` never happens (T+60 reached via `suspended`); `past_due → abandoned` never; `active → deleted` is never executed; no edge out of purge; `pending` edges only to `wizard_in_progress`; `pending_accept` edges only to `waiting_for_payment`; `waiting_for_payment` edges exactly rows 8/9 — never directly to `active`, `suspended`, `deleted`, or `abandoned`. Any transition not listed refuses as `invalid_transition` at the guard — one audit row, zero writes.

- **D3 — Workflow identity and namespace (shape, not mechanics).** One workflow execution per tenant per lifecycle epoch; `workflowID` derived deterministically from `tenants.id` and the saga kind (exact format DEFERRED); namespace **`csprng-onboarding` — shared, never per-tenant** (ADR-002 `:41`; ADR-011a D7 and D3 residue law); workflow inputs/outputs carry **opaque envelopes only** (bytes/base64) — no PII, no card data, no identity records — SDK-boundary validation enforces the class; history retention after settlement + dispute window per ADR-002 `:23-29`.
- **D4 — Execution binding and carrier discipline.** (i) every row of D2 commits through the workflow; (ii) `tenants.status` is the one carrier (ADR-011a D6 — one lifecycle, one carrier); the workflow is its writer of record; (iii) guard ordering: `plans/precondition reads` (fail-closed) → CAS predicate `WHERE status = '<predecessor>'` → single shared transaction writes the status cell, the same transaction emits the one audit row (`(tenant_id, transition-class, verdict)` — mask-only per ADR-012 `:83` / ADR-011a D9); zero rows ⇒ refused, zero writes, refusal audit row; (iv) the CAS predicate encodes the corroboration law, not a caller's claim — e.g. row 8 requires the confirm-seam read (`metadata.plan_key`-sanity discipline, ADR-012a `:90-104`) at the same instant as the guard; (v) the request path never writes the status cell; the ops lane forwards, core guards — ops never calls the gateway (ADR-041 D13 carried), pages never call core (ADR-041 D3 via ADR-041 D13).
- **D5 — Fail-closed refusal and ambiguity semantics.** (i) Temporal engine down/unreachable ⇒ the transition refuses visibly; pages render the ADR-041 D6 recovery affordance (re-invite / retry-with-fresh-session) — never a partial advance, never last-write-wins; (ii) undecidable evidence ⇒ remain at current state; alert; **one refusal audit row**; (iii) every transition and every refusal emits exactly one `(tenant_id, transition-class-or-refusal-class, verdict)` row (ADR-011a D9 invariant; mask-only; no card data, no slug, never a third class without an ADR); (iv) replay idempotent — workflowID dedup + effect-idempotent activities (`ON CONFLICT DO NOTHING`-class); re-entering `provisioning` is by the same workflow (row 5) — never a new execution per retry; (v) `invalid_transition` is a named class through ops (403/422 per ADR-041's refusal classes) never a silent advance.
- **D6 — Projection and event emission.** `getTenant`/`getStatus` stay synchronous reads; the workflow commit triggers the after-commit projection (`JourneyStepCompleted` per TKT-316m's progressing record) — emitting first or record-second is the class this ADR forbids; order is: commit → emit. ADR-041d remains valid as the projection arc; the "engine of provisioning only" clause of its `:262` is superseded for the *execution carrier* only — and does so **by addition in this ADR, never by editing ADR-041d**.
- **D7 — Enforcement surfaces (named now; exist before any consuming lane claims green).** (1) a `contracts_test` equal-set pin over rows D2 — unlisted edges refused as `invalid_transition`; (2) a `TestGuardExclusionExhaustive` — every row × every direction both passes and fails at the right predicate; (3) CAS parallel-write test — exactly one winner racing one transition commits; (4) refusal-zero-writes test — zero `tenants.status` writes + exactly one refusal audit row; (5) PII-grep over workflow arguments/results; (6) the after-commit emission order test; (7) an engine-down conformance test against the D5(i) affordance; (8) a static gate: no non-workflow caller writes the `status` cell (the seam classes at `services`/`journey.go` enumerated; every hit is a refusal-class defect).
- **D8 — Scope fence.** Booking re-ruled nowhere here (ADR-003/ADR-007/ADR-002 own it). The SaaS/founder `/onboarding/*` lane at `apps/admin` is out of this ADR (Deferred — user ruling owed). No migration and no status-CHECK widening lands here; tokens and widenings ride the consuming build (ADR-011a D4/D11; additive DROP + re-ADD discipline). The bypass three-layer state (wherever it sits in the tree) is not this ADR's concern and is not cited.
- **D9 — Carrier non-rewrite honoured.** ADR-011 stays byte-frozen; ADR-041 stays byte-frozen; ADR-041d stays `reviewed` until the user accepts it; ADR-011a stays authoritative for tokens, timer values, timers (two; the `pending_accept` window and the `past_due` cycle), purge gates, and the empty-tenant reaper. This ADR rules **execution only**.

## Alternatives rejected

- **Keep the journey fully synchronous over gRPC (status quo)** — the defining failure mode at HEAD is the one the record already carries: synchronous writes hold no carrier if the request dies mid-transition, the 401 dead-end class in `apps/ops` wipes session, and Half-2 has no path existence at all today. Rejected — durability is the obligation ADR-011 §6 itself names.
- **NATS JetStream as the transition carrier** — ADR-030's class test routes any state transition carrying money or compensation, or of saga-lifetime, to Temporal; saga-lifetime and money-bearing describes all Half-2 legs. Rejected.
- **Per-tenant Temporal namespaces** — reaping and residue costs multiply; the shared `csprng-onboarding` namespace is the accepted pin for both legs and the history-privacy posture already holds there (ADR-002 `:41`, ADR-011a D3). Rejected; never re-argue at build.
- **New wire tokens to describe the gate (`invite_accepted`, `payment_received`, `complete`)** — ADR-011a's rulings bind (never minted; never as enum widenings without an explicit user ruling + ADR-011-class amendment). Rejected here by construction.
- **An event-sourced / outbox-shadow ledger as the transition authority** — violates ADR-011a D6 ("one lifecycle, one carrier") and doubles reconciliation cost without closing any ADR-002 gap. Rejected.
- **Lettered sibling under ADR-011 (ADR-011b)** instead of a fresh ADR — binds the carrier under ADR-011's namespace, honoured, but cannot silently carry ADR-041 (its sibling reviewers and audience differ) nor ADR-002; the spelling "ADR-011b" would also falsely suggest the lifecycle-machine sibling family owned the carrier. The lettering rule is for verdict-level amendments to an accepted parent; this is a cross-parent carrier ruling. Rejected (note: if the review board rules lettering cleaner, the rename is a rename, not a rewrite).
- **Fold Half-1 and Half-2 into separate ADRs** — the corpus is about to build two halves of one FSM; two ADRs invites two forks of D2's table, which is exactly the corpus-fork failure this cut exists to pre-empt. Rejected.

## Consequences

What becomes true:

- The market lane becomes buildable honestly: `pending_accept → waiting_for_payment → wizard_in_progress (phase 2) → active` becomes a real, durable path, under the same carrier discipline as the Half-1 founder lane; the four Half-2 tokens may now be designed with carrier certainty (not dispatched — Deferred).
- The audit invariant stops being aspirational: every committed transition and every refusal writes exactly one row, observably — the D7 tests make the invariant machine-checkable.
- The fail-closed boundary moves once, correctly: engine-down pages the ADR-041 D6 affordance; no partial advance is expressible — the refusal class is the only outcome of an undecidable read.
- Zero migration at cut; CHECK widening and token constants ride the consuming build per ADR-011a D4/D11. Zero wire-enum change. Zero proto change beyond what the consuming build emits (emit a named field only if needed at that stage).

What becomes harder / accepted costs:

- Every transition now pays a workflow round-trip in the request path (sub-second in healthy dev venue; never claimed as production-measured — measured at the build).
- The guard becomes a genuine distributed dependency (engine health) — its absence refuses transitions; the refusal UX must land with D5 (pages ship D6 affordance unchanged).
- The `contracts_test` guards must be maintained on every future ADR-011-class amendment — engine drift becomes a CI failure by design (that is the point).

What changes for ADR-041d: nothing on paper; by implementation, the projection observes a durable record — its "Coexist; not redundant" clause yields here by addition for the execution carrier only (recorded, never rewritten).

What changes for ADR-041/ADR-041d/ADR-041a: unchanged for their review owners; the dispatch of any consuming ticket is user-ruled.

## Deferred

| Item | Owner | Blocks | Trigger to revisit |
| --- | --- | --- | --- |
| WorkflowID exact format + saga-kind vocabulary | architect + backend-lead | the consuming build's executor | At the consuming build's cut (user-ruled); never invented in the build's first commit |
| Signal/update vocabulary + per-edge transition handlers | backend-lead + security | the consuming build | Same |
| Retry/timer/dwell sets for the Half-1 legacy legs (carry §6 values or re-rule) | backend-lead; product rules the Half-2 dwell values | the Half-2 first slice | The two-phase consuming ticket cut |
| SDK swap landing + durability smoke on pgtest (`up-to 000051_plan_manifest`) | backend-dev (user dispatch) | rows 6–10 entirely | `TKT-368a` dispatch ruling (user's) |
| The phase-2 wizard completion carrier (which op the phase-2 wizard fires) | user + backend-lead | rows 8–10 verification | The Half-2 consuming ticket cut |
| Phase-2 `wizard_in_progress` completion → `active` — the corroboration law exactly as ADR-011a row 10 pins it | user + backend-lead | the Half-2 acceptance test | Same |
| The SaaS/founder `/onboarding/*` lane ride + whether it joins this carrier | user + architect | any founder-lane parity claim | Explicit user ruling only |
| ADR-041d acceptance + TKT-316m build dispatch | user | none of this ADR's cut | user ruling |
| Enforcement suite as its own ticket vs. folded into the consuming build | backend-lead + PM | D7 rows 1–8 | the consuming ticket cut |
| Retention purge proof for histories carrying `tenants.id` (post-settlement window); dual-control unchanged | security + architect | purge execution leg | the purge consuming build (ADR-011a D7) |
| `TKT-316h` attach/swap seam dispatch (rows 12/13 payment-failure and payment-confirmed source) | user + product | rows 12/13 expressibility at production | `TKT-316h` dispatch ruling |
| Production gate declaration (ops cadence, production stage poll, cutover owner) | user + devops-lead | production Half-2 go-live | explicit user cutover ruling |

## References

- [ADR-011 — Tenant Provisioning Journey](ADR-011-tenant-provisioning.md) — the frozen machine `:246-258`; §6 workflow sketch `:181-217`; Accepted at `:5`. Cited verbatim for rows D2-2/3/4/5/11/15/16; frozen by this cut.
- [ADR-011a — The tenant grace lifecycle (and the two-phase / payment-gate extensions)](ADR-011a-tenant-grace-lifecycle.md) — transition table `:150-171` (rows D2-1/6/7/8/9/10/12/13/14/17/18); dwell/anchor laws; one carrier `:176-182`; D9 `:233-237`; D7 `:213-221`; acceptance record `:465` (2026-11-14 user act). Cited verbatim for the extended machine and the two-phase legs.
- [ADR-002 — Durable Workflow Orchestration with Temporal](ADR-002-temporal-workflows.md) — namespace table `:30-43` (`csprng-onboarding` — shared); opaque-envelope/history privacy `:23-29`; sequential-onboarding clause `:17-18`.
- [ADR-041 — Tenant-admin journey transport](ADR-041-tenant-admin-journey-transport.md) — transport/origin separation `:43-51`; D3 `:55-71`; D6 `:101-118`; D9 step map `:121-155` (payment step `:147`; checklist rule `:153`); D13 `:213-227`; Enforcement `:296-304`; byte-frozen by this cut.
- [ADR-041d — Universal journey state streaming](ADR-041d-universal-journey-state-streaming.md) — projection contract (D2, D7); `:262` yields its execution-carrier clause here by dated addition (never a rewrite).
- [ADR-012a — Plan registry and subscription mechanics](ADR-012a-plan-registry-and-subscription-mechanics.md) — `patchTenant(slug, { plan })` seam discipline `:90-104`; corroboration laws for rows D2-8/12/13.
- [ADR-004a](ADR-004a-rbac-full-role-matrix.md) (D3 `:171-188`, D9 `:258-267`) and [ADR-004b](ADR-004b-ephemeral-first-admin-scope.md) (`:81,:83`) — the `(role, stage)` discriminant and the admittance window carried without re-rule.
- Code at HEAD: `apps/core/internal/journey/provision_workflow.go:104-177,232,361` (retry/workflowID/executor), `provision_seam.go:1-50` (Temporal seam absent at HEAD), `contracts_draft.go:40-76` (type + `AllowedTransitions`), `proto/csprng/tenant/v1/tenant.proto:100-109` (wire mirror). Verified at this cut's session; the consuming build re-measures at its dispatch.
- [docs/tickets/TKT-368a — Temporal SDK swap and worker](TKT-368a-temporal-sdk-swap-and-worker.md) — the SDK-engine prerequisite (drafts only; dispatch owed to the user). No ticket in this cut is thereby created, referenced as in-flight, or implied to be dispatchable.
- [docs/tickets/TKT-316m — tenant journey universal streaming build](TKT-316m-tenant-journey-universal-streaming-build.md) — the projection sibling this carrier emits into; no dispatch implied.

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades this ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, `B−` floor. One half per reviewer; the overall grade is the lowest half.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context | <A+..F> | <the tree-state or acceptance-citation relied on — re-measured, never inherited> |
| B — Goal | <A+..F> | <how the ruling is stated — the exact combined transition table present at D2, or its absence> |
| C — Substance | <A+..F> | <each edge reachable and expressible — or which one is not, and why B− or above> |
| D — Alternatives | <A+..F> | <absence of a named rejection with reason, or none> |
| E — Deferred | <A+..F> | <any Deferred row without owner/trigger, or none> |
| F — Exposure | <A+..F> | <anything not fail-closed: unlisted edge admitted, refusal audit absent, direct write reachable> |

Review record:

| Date | Reviewer | Verdict | Notes |
| ---- | -------- | ------- | ----- |
| (cut 2026-11-16) | Supervisor (author) | draft cut | Not submitted; author grades nothing; submission to architect + backend-lead + security owed (user-observable next step) |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | ------------------- |
| 2026-11-16 | **ADR-049 cut (draft) — the tenant journey's state transitions execute on Temporal; both Half-1 and Half-2 halves of the combined machine ride one carrier at shared `csprng-onboarding`** | The user asked "which ADR pins the Journey state transition via Temporal", was given the measured corpus answer (frozen machine at ADR-011 §6 + ADR-011a's timer-pinned carrier + ADR-041d's disclaimer-by-addition), ruled "new ADR", pinned the depth to shape-plus-enforcement (dwells/signals/mechanics policy stays in Deferred), and pinned the vehicle to a fresh ADR by number — `ADR-049`, held free since `ADR-048` was taken by the CqRS cut. The combined table (D2) quotes ADR-011/ADR-011a/ADR-041/ADR-012a verbatim; nothing is re-derived and no accepted byte is edited. | Lettering under ADR-011 (rejected — cross-parent binding; carrier ≠ machine extension only disjoint for Half-2 mechanics); ruling ADR-041d "the engine clause yields in place" (rejected — edits a reviewed-not-accepted byte-frozen file, and a lettered attachment would duplicate 041d, not replace it); narrowing the ruling to bug-class repair only (rejected — it does not follow from the user's words; the carrier is the decision needed before Half-2 builds). |
