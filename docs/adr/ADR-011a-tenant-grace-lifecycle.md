<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-011a — The tenant grace lifecycle: `past_due`, dwell, de-provision, soft-delete, purge (lettered sibling of ADR-011)

- **Status:** proposed
- **Tags:** architecture, backend, security — max 3, most-specific first
- **Date:** 2026-11-14
- **Linked ticket:** `docs/tickets/TKT-049-tenant-journey-impl.md` (the tenant-journey ticket whose frozen machine and wizard book this ADR extends). Implementation sits with a consuming build ticket cut **after** this ADR reaches both review halves' ACCEPTs and **the user's** acceptance — acceptance is the user's alone. No build ticket is cut at this file.
- **Author:** architect · **Reviewers:** `security` (the security half — delete path, the purge gate, fail-closed order, audit rows, the uncertified-copy boundary) and `backend-lead` (the buildability half — carrier existence at HEAD, the transition-map extension, the migration obligation, the workflow-timer wiring). The `architecture` tag travels with the brief that dispatched this cut; the author may not grade their own half, so no overall grade is issued at the cut, and the two reviewer halves carry the review. If either reviewer requires a structural half distinct from the author, the user names it at the review gate — the author requests it here rather than self-route.
- **Parent ADR state at HEAD:** ADR-011 is **`accepted`** at HEAD (`docs/adr/ADR-011-tenant-provisioning.md:5`; it carries no review-rubric apparatus — it predates it). This sibling **erodes no accepted byte of ADR-011**: its text, its transition map as printed at `:246-258`, its wizard/abandoned reap constants, and its DDL sketch are preserved verbatim. This sibling rules an **extension** to that machine, nothing else, and the frozen bytes stay frozen.
- **Linked records:** the Product ruling packet (2026-11-14, read-only, in-session; recorded verbatim by the Supervisor at `docs/sessions/2026-11-14.md:266-277`); the sequencing ruling (user, 2026-11-14, in-session, this session's dispatching brief — cited verbatim below); the journey time-box coupling ruling (user, 2026-11-14, option (b); `docs/sessions/2026-11-14.md:250-257`; record of the earlier forward-coupling at commit `7f37ad1c`).

## Purpose

ADR-011 (accepted) freezes the tenant lifecycle at `wizard_in_progress → provisioning → active → (suspended) → deleted`, and nothing in the corpus defines what happens between a tenant's **payment failing** and its **hard destroy**. The Product ruling packet (2026-11-14) fills exactly that gap with six rulings; this ADR is the named vehicle that carries them — a lettered sibling of ADR-011, because it is an ADR-011-class amendment (it extends the accepted machine and its reap discipline) and because the ADR lettering rule (`docs/adr/README.md` — lettered suffix under the parent number, each sibling with its own lifecycle, the parent byte-frozen) makes it the only correct shape. Why now: the packet is landed, the 2026-11-14 sequencing ruling unblocks this cut in parallel with the security lane, and the journey time-box coupling is forward-coupled to this ADR's landing — it lands nowhere else, and nowhere sooner.

**Sequencing ruling (user, 2026-11-14, in-session; authoritative; verbatim):**

> "ADR + security now; legal skipped — notice copy remains uncertified, ADR does not unblock copy; security's ruling goes in parallel."

## Audience

| Agent | Acts on what here |
| --- | --- |
| `architect` | owns this sibling — the placement decision (lettered sibling, §Numbering), the transition-map extension shape, the timer-owner and record-carrier pins, the fail-closed order |
| `security` | **reviewer.** Owns the security half — the purge leg's operator sign-off gate, the fail-closed order, the mask-only audit rows, the uncertified-copy boundary, and the delete path (the security ruling is dispatched in parallel with this cut; its rows are cited Deferred and carry once filed) |
| `backend-lead` | **reviewer.** Owns the buildability half — whether the named carriers exist at HEAD, whether the transition-map extension is expressible in the frozen-machine carrier at the consuming lane, whether the migration obligation is dispatchable |
| `backend-dev` / the consuming build lane | implements the extension at its own dispatch — the `AllowedTransitions` change, the `past_due` value + its migration, the two sweeps and the purge-request timer, the six notices, the reactivation seams. **Not dispatched by this ADR** |
| `database-lead` | owns the migration chain for the `past_due` widening (Go-first; see D4) |
| `product` | owns every notice's **copy** (blocked on legal — see D6 and Deferred), the reactivation UX strings (out of scope here), and every Deferred row carrying an owner of **product** |
| `frontend-dev` / `frontend-styling` | owns nothing here — the billing-surface banner's rendering is the billing page's (`ADR-041 D9` carrier); no browser surface, markup, or copy is pinned by this ADR |
| `project-manager` | owns `docs/adr/README.md`'s index row for this sibling (added at PR-promotion, not by this cut) and any ticket the consuming lane needs |
| `devops-qa` | owns the doc-integrity gate reading this file at close; nothing else |

## Context

Every claim below was re-measured at HEAD on 2026-11-14 (this session) or is cited to a record that was.

### What the Product ruling packet carries (2026-11-14, read-only; cited verbatim, never re-derived)

Recorded verbatim by the Supervisor at the time of the packet (`docs/sessions/2026-11-14.md:266-277`, section `2026-11-14T17:35:32+08:00`). The load-bearing rulings, restated with their anchors:

1. **A new state exists.** The tenant lifecycle gains **one new state: `past_due`**, entered from `active` only — NOT `suspended` (held by operator reasons), NOT `abandoned` (the no-infra wizard terminal, 24h reap; TKT-049 Decision log, 2026-09-12 row, `proposed` slug-reservation mechanics), and NOT Stripe's `past_due` subscription class — Stripe classes are corroborating telemetry, never a lifecycle input (ADR-012a D6, `:98-104`; ADR-041 D11, `:173`). **The namespaces are separate and are never mapped onto each other.**
2. **`past_due` is not driven off raw webhooks.** It is driven only off the **confirm attach/swap seam failing/absent at the transition** (the ADR-012a D5/D6 confirmation discipline — `docs/adr/ADR-012a-plan-registry-and-subscription-mechanics.md:90-104`). **ADR-041 D11 webhooks** (`docs/adr/ADR-041-tenant-admin-journey-transport.md:173`) **are corroborating telemetry only; the lifecycle state enters ONLY on the confirm seam's failure surface.**
3. **T+0 anchor = the transition into `past_due`.** Never a calendar-month boundary; never "days since creation".
4. **Dwell T+0…T+30** in `past_due`. **T+30**: de-provision — compute quiesced, marketplace unservable; **data/schema/namespace/slug preserved** (dormant). **T+60**: `suspended → deleted` — the HEAD edge reused verbatim (`docs/adr/ADR-011-tenant-provisioning.md:256`), reused without redefinition. **T+90**: purge floor — irreversible hard-destroy **only after operator sign-off recorded at this ADR's close** (recorded now, at the cut, as a gate of the purge leg — see D7); destruction never at an automated timer alone.
5. **Notices — six, anchored:** T+0 · T+7 · T+15 · T+27 · T+57 · T+87 — via **transactional email + billing-surface banner** (the ADR-030 carriers; ADR-030 is `reviewed`, acceptance is the user's alone — this ADR carries citations only, it does not accept ADR-030 and it does not widen its channel set). **No SMS, no push, no IM, no ADR-030 in-app store promotion** (the Q2 in-app promotion is a product Q2 call, not this ADR's). **Notice copy is blocked** — legal uncertified (sequencing ruling, verbatim above). This ADR pins cadence, anchor, and required-content-shape only; **no string is ruled and none may ship from this file.**
6. **Reactivation preconditions (payment confirmation, always):**
   - **In `past_due` (pre-T+30):** self-serve on confirmed payment at the attach/swap confirm seam (ADR-012a D5/D6); retry classes unchanged.
   - **In `suspended` (T+30 ≤ T < T+60):** reactivation on payment confirmation PLUS re-provision — the ADR-011 provisioning path re-runs **idempotently** (namespace/schema/mount/prefix, the same steps); **slug and tenant id never change**; no re-invite, no fresh wizard.
   - **In `deleted` (post-T+60):** **operator-assisted restore only**, best-effort, **no SLA** — precondition read (payment confirmed; purge not started; namespace/schema restorable) **all fail-closed**; if any is unreadable, restore refuses.
   - **In purge (post-T+90):** **never.**
7. **Grandfathering:** P3 relationship-grandfathering per the 2026-11-12 P3 pack — relationship only; re-opens only at user re-ruling; meters untouched (`docs/sessions/2026-11-12.md:947`).
8. **Time-box coupling (user, 2026-11-14, option (b); recorded in `docs/sessions/2026-11-14.md:250-257` and the packet `:276`):** the journey/first-admin time-box inherits **7 calendar days (UTC)** — the 7-day customer-grace value — forward-coupled ONLY at this ADR's landing. **This ADR is the named vehicle; the inheritance lands here (see D8).** SLA study explicitly not coupled (one constant only).

### What HEAD actually carries (measured 2026-11-14)

- **`past_due` appears nowhere in the tree.** No migration creates it; `apps/core/internal/journey/contracts_draft.go` `AllowedTransitions` (`:70-76`) carries `wizard_in_progress → provisioning|abandoned`, `provisioning → active|provisioning_failed`, `provisioning_failed → provisioning`, `active → suspended|deleted`, `suspended → active|deleted` — **no `past_due`, no `past_due → *`, no `active → past_due`**. A new `TenantStatus` constant, a map widening, and a status CHECK/constraint wherever the vocabulary is bound (e.g. `000006_tenant_journey_checks.up.sql` class) are the consuming build lane's to land — not this file's, and not a file edit here.
- **The `tenants.status` column carries the lifecycle** (`docs/adr/ADR-011-tenant-provisioning.md:246`); `abandoned` was added by the TKT-049 fold as the terminal for reaped wizard rows — the one precedent for widening this column after ADR-011 landed accepted, added additively, with the parent's bytes preserved. This sibling follows the same additive discipline.
- **Migrations at HEAD end at `000047_provider_activation_outbox`** (`apps/core/migrations/000047_provider_activation_outbox.up.sql`); **`000048` is next** and the build lane owes it for the `past_due` widening (D4).
- **The confirm seam exists only as a design at HEAD** — ADR-012a D5/D6 pin it at the `TKT-316h` subscription attach/swap seam (`docs/adr/ADR-012a-plan-registry-and-subscription-mechanics.md:94-104`); core carries **no Stripe Subscription read anywhere** at HEAD (`grep -l Subscription apps/core --include=*.go` returns zero; ADR-012a `:53` records the same). The renewal-side confirm invocation the lifecycle fires on **does not exist yet either** — it is the SaaS lane's (`TKT-316h`) carrier, and this ADR pins the *class* of trigger (the confirm seam's failure surface), never an invocation that does not exist.
- **ADR-030 is `reviewed`, not accepted** (`docs/adr/ADR-030-notification-subsystem.md:3`); its email MVP carrier is ruled at `:151-152` (transactional email, per-tenant sender identity, `EmailSender` at `apps/core/internal/journey/email.go:53-54`); in-app store / SMS / push / IM / outbound webhook all stand **deferred** there. This ADR carries ADR-030 as a citation; acceptance of ADR-030 is the user's alone and is not implied by this cut.
- **Notices have no carrier at HEAD** — no notification worker, no notice store, no reminder emitter (ADR-030 `:60-70`). The six notices land with the consuming build, behind whatever ADR-030 carrier is accepted at that time; this ADR pins cadence, anchor, channel class, and fail-closed dispatch, never a mechanism.
- **The journey workflow lives at `apps/core/internal/journey/provision_workflow*.go`** (ADR-002 Temporal, accepted); ADR-002's namespace topology row for onboarding is `csprng-onboarding` (`docs/adr/ADR-002-temporal-workflows.md:41`). The timer owner ruled here is that lane.
- **`suspended → deleted` is HEAD** (`docs/adr/ADR-011-tenant-provisioning.md:256`); `active → deleted` is also HEAD (`:257`). The lifecycle reuses the former verbatim at T+60; the latter is not reused by this lifecycle (this lifecycle never deletes from `active`; the packet draws the path through `past_due` and `suspended` only).
- **`abandoned` is not reused, adjacent, or reachable** from this lifecycle. Slug-reservation reap (24h, hourly cleanup, TKT-049 Decision log 2026-09-12) applies to `wizard_in_progress` only and is unchanged.

### What is *not* this ADR's to decide

Notice copy strings (legal-uncertified — ruling verbatim above); any AT (assistive-technology page) text; the billing page's behavior in detail; any Stripe artefact change; any SaaS-lane change; any change to ADR-041c / ADR-041d bytes; any change to the ADR-008a custody ceiling; the dedicated-support offering (product D-16, deferred); the SLA-attestation price (product `verify`, study-gated); any numeric price anywhere; the deleted-restore's exact landing shape beyond the pinned preconditions (see D5 — the packet does not rule it and this ADR does not invent it); the exact renewal-confirm class mapping (named dependency of the consuming build — see D2).

## Decision

Numbering: `D1…D10` — fresh numbers inside this sibling; ADR-011's numbers are never reused or renumbered; ADR-011 is untouched. Each D names its failure mode; every failure mode below **fails closed**.

### Numbering — the lettered sibling is correct (recorded verdict)

This is an **ADR-011-class amendment** — the packet itself rules "ADR-011-class amendment owed (lettered sibling / fresh ADR — architect's pick)" (`docs/sessions/2026-11-14.md:272`). The pick: **lettered sibling**, by the ADR lettering rule (`docs/adr/README.md` — "Verdict-level amendments to an accepted ADR take a lettered suffix under the parent number — `ADR-NNNa-…`, then `b`, `c` in chronological order — each with its own lifecycle (the parent stays byte-frozen `accepted`)") and by corpus precedent: ADR-008a (Connect sibling of ADR-008), ADR-012a/b/c (siblings of ADR-012), ADR-018a/b (siblings of ADR-018), ADR-022a/b/c (siblings of ADR-022), ADR-038a, ADR-043b/c (siblings of ADR-043). A fresh number would (a) orphan the transition-map extension from the machine it extends — the extension's entire meaning is "ADR-011's frozen machine, widened additively"; (b) suggest a new decision domain where there is one decision domain (the tenant lifecycle) with one more state; (c) break the lettered-sibling discoverability the index relies on. The rejected alternative (fresh `ADR-048` — `000048` is reserved for the migration, and colliding the two would be a defect, not a convenience) carries no advantage. No `011a` existed at cut (`ls docs/adr/ | grep -i 011a` → empty, re-measured 2026-11-14 before this write).

**Freeze note.** Adding `past_due` (a new state, new edges, a new timer family, a new notice set) is an **ADR-011-class amendment**. The lettered-sibling form **erodes no accepted byte of ADR-011** (`:5`, accepted): ADR-011's text, its `AllowedTransitions` machine as printed (`:246-258`), its wizard/abandoned reap constants and timers, and its DDL sketch are preserved verbatim by this cut — this file edits nothing under `docs/adr/ADR-011-tenant-provisioning.md`. The sibling ruling EXTENDS; it does not supersede, redefine, or renumber. The 2026-09-12 TKT-049 pattern — widening the accepted machine additively, parent bytes preserved — is the precedent this follows.

### D1 — One new state: `past_due`; four legs; T+0 anchor; dwell and decay clocks

**Ruling.** The tenant lifecycle gains exactly one new state, `past_due`, and three new edges plus one reused edge, arranged as four anchored legs:

| Leg | Anchor | What happens | Carrier |
| --- | ------ | ------------ | ------- |
| Dwell | T+0 = the transition into `past_due` | Tenant serves on; payment-recovery window; notices at T+0, T+7, T+15, T+27 | this ADR |
| De-provision | T+30 | Compute quiesced; marketplace unservable; **data/schema/namespace/slug preserved** (dormant); edge `past_due → suspended` (new) | this ADR + consuming build |
| Soft-delete | T+60 | `suspended → deleted` — **HEAD edge reused verbatim** (`docs/adr/ADR-011-tenant-provisioning.md:256`), without redefinition; `deleted_at` class semantics per ADR-011 §4 (`:316-328`) carry over; notices at T+57, T+87 straddle this leg's edges | ADR-011 (reused) + this ADR (anchor) |
| Purge floor | T+90 | Irreversible hard-destroy — **only after operator sign-off** (D7); destruction never at an automated timer alone; notices at T+57, T+87 precede | this ADR |

- **T+0 is the transition into `past_due`.** Never a calendar-month boundary; never "days since creation"; never a billing-period anchor. All six notice anchors and both sweeps are computed from T+0.
- **The clocks are calendar days (UTC) from T+0.** T+30 / T+60 / T+90 are day offsets, not timers of wall-clock duration tuned per tenant.
- **`past_due` is entered from `active` only.** Not from `suspended` (operator-held reasons — an operator-reason suspension is never payment-touched by this lifecycle), not from `abandoned` (wizard terminal; no infra; nothing to de-provision), not from `provisioning`/`provisioning_failed` (payment is not on those paths). Any other source edge is misrouted and is refused.

### D2 — `active → past_due` fires only on the confirm seam's failure surface

**Ruling.** The `active → past_due` edge fires **only** on the confirm attach/swap seam's failure/absence at the transition — the ADR-012a D5/D6 confirmation discipline (`docs/adr/ADR-012a-plan-registry-and-subscription-mechanics.md:90-104` — price-object `metadata.plan_key` sanity check at the `TKT-316h` attach/swap seam; `patchTenant(slug, { plan })` admits only on that seam's confirmation).

- **Webhooks are corroborating telemetry, never the trigger.** The ADR-041 D11 webhook lanes (`docs/adr/ADR-041-tenant-admin-journey-transport.md:173`) and the Stripe subscription event classes they carry feed the tenant-record read projection and drift alerts only. **No Stripe event class, header shape, or signature verification result may, by itself, enter or exit `past_due`.** A `past_due`-class Stripe subscription is a *signal*; the lifecycle enters `past_due` only on the confirm seam's failure surface, and an alert is raised on divergence.
- **Fail-closed on the trigger itself.** A *decided* failure at the seam (the seam returns its refusal/failure surface at the transition — e.g. the renewal-attach confirmation resolves to payment-failed) enters `past_due`. An **undecidable** state — seam unreachable, subscription state unreadable, ambiguity — **refuses the transition**: no edge is taken, the tenant remains `active` or in its prior state, an alert fires, and the refusal is audited. Guessing the tenant into `past_due` on ambiguous evidence is forbidden, as is guessing it out of arrears.
- **Which concrete confirm invocation the renewal path binds** (the SaaS lane's attach/swap for the renewal cycle vs any other seam call) is **not ruled here**: at HEAD that invocation does not exist (`docs/adr/ADR-012a-plan-registry-and-subscription-mechanics.md:53`; the SaaS lane is `TKT-316h`, `Status: draft`). The consuming build names the exact seam call with `backend-lead` and product; this ADR binds only the **class** (the confirm seam's failure surface) and forbids every other class. A build that proposes webhook-driven, cron-driven, or operator-driven entry into `past_due` is out of contract with this ADR.
- **Retry classes are unchanged.** `past_due` entry creates no new refusal class; the ADR-012a D6/D8 vocabulary (`metadata_absent`, `metadata_mismatch`, `sanity_undecidable`, …) stands as ruled, and reactivation rides the same seam (D5).

### D3 — The transition map extension (at altitude; the consuming lane changes the machine)

**Ruling.** The extension to the frozen machine is, in full:

| Edge | Status at HEAD | Source | Guards (all fail-closed) |
| ---- | -------------- | ------ | ------------------------ |
| `active → past_due` | new | D2 | confirm seam failure surface only; undecidable ⇒ refuse + alert + audit; one audit row (D9) |
| `past_due → active` | new | D5 | payment confirmed at the attach/swap confirm seam (ADR-012a D5/D6); self-serve only; retry classes unchanged |
| `past_due → suspended` | new | D1 | T+30 sweep only (D5's timer, D7 of the build); data/schema/namespace/slug preserved; compute quiesced; marketplace unservable; audited |
| `suspended → active` | **HEAD, reused** (`docs/adr/ADR-011-tenant-provisioning.md:255`) | D5 | HEAD edge, **preconditions strengthened**, not redefined: payment confirmation PLUS idempotent re-provision (namespace/schema/mount/prefix, the same steps as the ADR-011 path); slug and tenant id never change; no re-invite; no fresh wizard |
| `suspended → deleted` | **HEAD, reused verbatim** (`docs/adr/ADR-011-tenant-provisioning.md:256`) | D1 | reused without redefinition; `deleted_at` class semantics per ADR-011 §4 carry over; audited |
| `deleted → (restore)` | new (restore leg) | D5 | **operator-assisted only** (never self-serve); precondition read — payment confirmed; purge not started; namespace/schema restorable — **all fail-closed, any unreadable ⇒ restore refuses**; best-effort, no SLA; the exact landing state and operator procedure are NOT ruled here (D-2) |
| `deleted → hard destroy` | new (purge leg) | D7 | **never at an automated timer alone**; requires the recorded operator sign-off (D7); irreversible; no edge back |

- **No other edges exist.** Empty rows: no `past_due → deleted` (T+60 is reached via `suspended`), no `past_due → abandoned` (namespaces are disjoint), no `active → deleted` reuse (this lifecycle never deletes from `active`), no `suspended → past_due`, no edge out of purge. Any other transition is `invalid_transition` at the guard, never a guess.
- **The frozen carrier changes at the consuming lane, not here.** `AllowedTransitions` (`apps/core/internal/journey/contracts_draft.go:70-76`), the `StatusPastDue` constant, and every status-binding CHECK (e.g. the `000006`-class vocabulary constraint) widen **at the consuming build ticket**, with the migration in the same commit as the model change per the Go-first chain (`docs/architecture/migration-policy.md` — Bun model → `PublicModels()`/`TenantModels()` registration → `migrate`-diff-generated SQL → same commit; never hand-written SQL for dev). This file pins no code and no SQL.
- **Slug lock held until `abandoned`-class terminal.** The slug remains bound to the tenant id for the entire lifecycle — `past_due`, `suspended`, `deleted`, through purge. No automated path returns a slug in this lifecycle to the available pool. The `abandoned` reap remains the only slug-releasing class and is untouched. Slug release (if ever) is an operator act outside this ADR, refused by default.

### D4 — Record carrier: `tenants.status` widening with a new `past_due` value; migration owed

**Ruling.** The lifecycle state rides the existing carrier: the `tenants.status` cell (`docs/adr/ADR-011-tenant-provisioning.md:246`) gains the new value `past_due`. **No new table, no parallel state column, no event-sourced shadow log is introduced** — one lifecycle, one carrier.

- **The migration is owed: `000048`**, the next number post-`000047_provider_activation_outbox` (`apps/core/migrations/000047_provider_activation_outbox.up.sql`), adding `past_due` to the status vocabulary (and widening any status CHECK/constraint that enumerates it) in the Go-first chain. **The build lane lands it; this ADR never hand-writes SQL and does not pin its column list beyond `status`.**
- **Refused carrier shapes** (recorded so they are not re-argued): a `tenant_grace` side table (splits the lifecycle across two rows — drift by construction); a `past_due` boolean (not a state — the four legs need the state name); deriving `past_due` at read time from Stripe state (a webhook-driven read of record — refused by D2); `subscription_status` reuse (a Stripe projection cell tracked under `TKT-316h`, never a lifecycle input).
- **The `abandoned` precedent stands**: widening this column additively with the parent's bytes preserved is the accepted pattern (TKT-049 fold). The new value is additive vocabulary; `wizard_in_progress`, `provisioning`, `provisioning_failed`, `active`, `suspended`, `deleted`, `abandoned` all keep their HEAD meanings and transitions.

### D5 — Reactivation preconditions: payment confirmation, always; three legs, three regimes

**Ruling.** Reactivation is payment-confirmation-gated on **every** leg, and the regime strengthens with decay:

- **In `past_due` (pre-T+30): self-serve.** Confirmed payment at the attach/swap confirm seam (ADR-012a D5/D6) takes the `past_due → active` edge. **Retry classes unchanged** — the seam's refusal vocabulary stands as ruled; nothing in this lifecycle adds, renames, or relaxes a class. The tenant-admin sees an ordinary confirm on the billing surface (the surface's detail is not pinned — D10).
- **In `suspended` (T+30 ≤ T < T+60): payment PLUS re-provision.** Payment confirmation alone does **not** serve the tenant: the ADR-011 provisioning path re-runs **idempotently** — namespace/schema/mount/prefix, the same steps as first provisioning (ADR-011 `:181-217`), `IF NOT EXISTS` semantics, workflowID dedup. **Slug and tenant id never change. No re-invite. No fresh wizard.** Until re-provision completes, compute stays quiesced and the marketplace stays unservable (refusing to serve early is the correct direction of failure). Audited as one transition per reactivation.
- **In `deleted` (post-T+60): operator-assisted restore only.** Best-effort, **no SLA**, never self-serve — the customer-facing contract carries no restore promise. The precondition read is three conjuncts, **each fail-closed**: (i) payment confirmed; (ii) purge not started; (iii) namespace/schema restorable (the tenant schema and the Temporal namespace survive, dormant, per D1 — if either is absent, restore refuses). **If any conjunct is unreadable — not merely false — restore refuses.** No partial restore, no restore-with-caveats, no operator "just this once".
- **In purge (post-T+90): never.** No restore, no exception, no escalation path. D7 records why purge is gated instead of automated.
- **All precondition checks refuse, never guess.** An unreadable check is a refusal, never a default-allow and never a default-deny-on-no-evidence dressed as success — it is a refusal with an alert and an audit row.

### D6 — Notices: six anchored, two carriers, copy blocked

**Ruling.** Six notices, anchored off T+0, dispatched by the journey workflow (D7) on the acceptance clock:

| Anchor | Leg context | Channel |
| ------ | ----------- | ------- |
| T+0 | entry into `past_due` | transactional email + billing-surface banner |
| T+7 | first reminder | transactional email + billing-surface banner |
| T+15 | midpoint | transactional email + billing-surface banner |
| T+27 | pre-de-provision | transactional email + billing-surface banner |
| T+57 | pre-soft-delete | transactional email + billing-surface banner |
| T+87 | pre-purge | transactional email + billing-surface banner |

- **Channels are closed.** Transactional email (the ADR-030 MVP carrier, `docs/adr/ADR-030-notification-subsystem.md:151-152`, on the `EmailSender` seam `apps/core/internal/journey/email.go:53-54`) and a **billing-surface banner** (the tenant-admin billing step's surface, ADR-041 D9's `/tenant-onboard/billing`-class row; its rendering, placement, dismissal, and interaction are **not pinned here**). **No SMS, no push, no IM, no ADR-030 in-app notice-store promotion** — the in-app store's MVP promotion is a product Q2 call and is out of this ADR. No other channel is admitted by amendment short of a new ADR.
- **ADR-030 is `reviewed`; this ADR does not accept it.** Citations only. If ADR-030 is rejected or its email carrier changes at acceptance, the build re-binds the channel — the anchors and the fail-closed dispatch rule survive the re-bind.
- **Fail-closed at dispatch.** An undeliverable notice — ESP refusal, unresolvable recipient, banner unservable — is **an alert, never a skip** (the ADR-030 D5 discipline: fail-closed at dispatch, fail-open nowhere; `docs/adr/ADR-030-notification-subsystem.md:60-75`). A missed notice is a paged event and an audit row, not a logged line. **Notices never block the lifecycle timers** (a dead ESP must not freeze de-provision) and the lifecycle never silently skips a notice (an unserved notice is visible, counted, and alerted).
- **Required-content shape, only.** Each notice must convey, in the reader's locale-neutral structure (no string ruled): (a) a payment did not succeed; (b) the lifecycle position and the next anchored deadline (T+30 / T+60 / T+90 class, mask-only — no date arithmetic re-derived by the client); (c) the consequence class of the next anchor (de-provision / soft-delete / purge); (d) the reactivation path for the current leg (D5); (e) where the tenant-admin confirms payment. **No amounts, no card references, no PAN — and no string of any kind is pinned by this ADR.**
- **Notice copy is legally uncertified, by ruling.** The sequencing ruling (verbatim, Purpose) skips legal; **this ADR pins cadence/anchor/required-content-shape only — it does not unblock copy, and no notice may ship copy that legal has not certified.** Every notice's copy is owed by product against a legal certification that does not exist at HEAD; until it does, T+0/T+7/T+15/T+27/T+57/T+87 are anchors with an unrenderable body, and the build's dispatch gate refuses an empty or placeholder body (fail-closed — an uncertified or missing body is an alert, never a send of invented text).

### D7 — Timer owner and the purge gate: the journey workflow; never an automated destroy

**Ruling.** All lifecycle timers are owned by the **journey workflow at `apps/core/internal/journey`** (Temporal, ADR-002 accepted; the `csprng-onboarding` namespace row, `docs/adr/ADR-002-temporal-workflows.md:41`), not by cron, not by the webhook lane, not by the gateway, and not by a per-tenant ad-hoc goroutine.

- **The timers:** T+30 sweep (`past_due → suspended` + de-provision), T+60 sweep (`suspended → deleted`), T+90 purge-request, plus the six notice dispatches (D6). Temporal timers are durable across restarts and redeploys (ADR-002); a wall-clock cron cannot hold a T+87 notice to the hour through a redeploy without its own durable store, which this design refuses to mint.
- **The purge never executes on a timer alone.** At T+90 the workflow **requests** the operator sign-off and **blocks**: it emits a purge-request record (mask-only, D9) and waits on a human act. **Destruction occurs only after the sign-off is recorded** — operator identity, date, verification performed, one row per purge execution, carrier per D9. If no sign-off is recorded, the tenant remains in `deleted` with data preserved, indefinitely; the workflow re-requests on a bounded cadence and never escalates to destruction by timeout.
- **The sign-off gate is recorded NOW — at the cut — as a gate of the purge leg.** This is the recorded gate the packet names ("never before operator sign-off at the ADR close", `docs/sessions/2026-11-14.md:272`). It binds the consuming build, the purge workflow, and any operator runbook; it is not deferred, not implied, and not satisfied by the acceptance of this ADR. **Acceptance of this ADR is not a purge approval.** Each individual purge executes under its own recorded sign-off.
- **Timers refuse rather than guess.** Unreadable tenant row, undecidable timer state, missing audit carrier, absent sign-off → no edge is taken; an alert fires; the timer re-evaluates on the next tick. A timer that cannot read never destroys, never de-provisions, and never marks `deleted`.

### D8 — The seven-day time-box: THIS ADR is the named inheritance point

**Ruling (recorded, not chosen).** The journey/first-admin time-box inherits **7 calendar days (UTC)** — the 7-day customer-grace value — exactly as ruled by the user (2026-11-14, option (b); `docs/sessions/2026-11-14.md:250-257`) and restated in the packet (`:276`): "the journey/first-admin time-box inherits **7 calendar days (UTC)** — the same constant as the Notice-2 threshold; ruled facts only at the forward-coupled lifecycle-ADR amendment (per the earlier record at `7f37ad1c`); SLA study explicitly not coupled (couples one constant only)."

- **This ADR is the named vehicle; the inheritance lands here.** At this ADR's landing, the constant for the journey/first-admin time-box is **7 calendar days (UTC)**; the journey/first-admin surface(s) that carry a time-box inherit it at their own lanes (the consuming build and the ADR-004b lane record where the value binds); **no other time-box, TTL, or budget couples to it.** ADR-011's 24-hour wizard TTL and the 168-hour (7-day) invite TTL are HEAD facts and are **not** re-ruled here; the SLA-attestation study is **explicitly not coupled** (one constant only).
- **The whole-window vs first-threshold ambiguity — recorded verbatim, in this row, unresolved by this ADR.** Product flagged it explicitly (`docs/sessions/2026-11-14.md:277`): "the recorded (b) coupling phrase names a 7-day 'customer-grace value' without pinning whole-window vs first-threshold — ruled as recorded at the 7-day value; the 30-day full-window reading is the user's to re-anchor at the lifecycle ADR." **This ADR rules it as recorded: 7 calendar days (UTC), the T+7 first-threshold constant — NOT the 30-day dwell window.** The 30-day full-window reading is not adopted here and is **the user's to re-anchor at this ADR's review** if they want it; no agent may silently resolve it either way. If the user re-anchors to the 30-day variant, this D8 row is superseded by a dated appended row — never rewritten.
- **This D8 row is the inheritance.** Nothing else in the corpus carries it — not ADR-011, not TKT-049, not ADR-004b; the coupling is forward-only and lands exactly here.

### D9 — Audit rows: mask-only, one per transition, no PAN or money values

**Ruling.** Every transition and every refusal in this lifecycle writes exactly **one audit row**, on the ADR-012 D6 / ADR-041 D6 class discipline:

- **Carrier:** the ADR-012 D6 carrier named at HEAD — platform leg `apps/core/internal/audit/platform_logger.go` (`PlatformAuditLogger.Log`, single transaction into `public.platform_audit_log` + outbox, migration `000019_platform_audit_log.up.sql`); tenant leg the tenant-scoped `AuditLogger` (`apps/core/internal/audit/logger.go`) once the tenant schema exists; journey-pre-tenant rows ride `deps.PlatformAudit` (ADR-012 D6, `docs/adr/ADR-012-premium-feature-gating.md:89-93`). No new emitter API is invented; action strings name themselves at the emit sites at the consuming build (the ADR-012a D8 pattern).
- **Shape:** mask-only tuples — `(tenant_id, transition-class-or-refusal-class, verdict)` plus trace/request identity — the ADR-012 D6 / ADR-012a D8 discipline. **No freeform metadata. No slug, no email, no name, no address. No PAN, no card fragment, no amount, no currency, no balance, no invoice id, no price, no subscription id** — Stripe objects appear nowhere in a row; a transition is a state fact, not a money fact.
- **One row per transition** — including the `past_due → suspended`, `suspended → deleted`, `deleted → restore`, purge-request, and each notice-dispatch failure — and one row per refusal. A transition with no row is indistinguishable from a bug; this ADR forbids that ambiguity (the ADR-012 D6 invariant).
- **Notice-dispatch audit rows** carry `(tenant_id, notice-anchor, dispatch-verdict)` — anchor, not content; never the body, never the recipient.

### D10 — Scope fences (reaffirmed)

**Ruling.** This ADR pins no support offering (the dedicated-support add-on is product D-16, deferred), no SLA price (product `verify`, study-gated), no refund semantics ("no money moved ⇒ no refund semantics" — product's sentence, routed for user confirmation with legal; **not ruled here**, and this ADR asserts nothing about refunds), no Stripe artefact change, no SaaS-lane change, no billing-page behavior in detail, no AT page text, no ADR-008a custody-ceiling change, and **no string of customer-facing copy anywhere**. If a future revision needs any of these, it enters by amendment with its own review — never by reading this D10 as licence.

## Alternatives rejected

| Alternative | Why rejected |
| --- | --- |
| **Webhook-driven `past_due`** (Stripe `customer.subscription.updated` etc. fire the transition) | Violates the packet's D2 ruling verbatim; webhooks are corroborating telemetry (ADR-012a D6; ADR-041 D11). A webhook-driven state machine grants on evidence the platform did not verify — the exact class ADR-012a's confirm-seam discipline exists to refuse. **Rejected.** |
| **Calendar-month-boundary or "days since creation" anchor for T+0** | Re-anchors decay to an arbitrary clock unrelated to the failure; two tenants failing on the same day would diverge by cycle phase; notices would anchor to nothing the customer can predict. The packet rules T+0 = transition into `past_due`. **Rejected.** |
| **Reuse the `suspended` state for payment-failure dwell (skip `past_due`)** | `suspended` at HEAD is operator-held (non-payment, TOS — ADR-011 `:35`) with `suspended → active` resume semantics that bypass payment; overloading it with payment dwell would silently widen who can resume without paying and would erase the dwell-period notice cadence the packet pins. **Rejected.** |
| **Reuse `abandoned` for lapsed payment ("abandoned tenant")** | `abandoned` is the no-infra wizard terminal with a 24h reap and no data; a paying tenant has infra, data, and an id — conflating them would reap real data on the wizard TTL. **Rejected.** |
| **Map tenant `past_due` onto Stripe's `past_due` class 1:1** | Couples lifecycle state to a vendor enum (vendor renames/retirements become our schema changes); makes webhook delivery a precondition of state truth; breaks the confirm-seam discipline. Separate namespaces, ruled by the packet. **Rejected.** |
| **Fresh ADR number instead of the lettered sibling** | Orphans the extension from the machine it extends; breaks lettered-sibling discoverability; `000048` is reserved for the migration. Reasoning in §Numbering. **Rejected.** |
| **Purge on an automated T+90 timer** | Irreversible hard-destroy on a cron misfires on clock skew, on a paused workflow readied-then-woken late, and on operator absence — there is no acceptable false-positive class. The packet bans it; D7 records the human gate. **Rejected.** |
| **Reactivation on payment confirmation alone post-T+30 (no re-provision)** | Leaves compute quiesced serving stale/absent artifacts while the record says active — a serving, billing, and data-integrity hazard; namespace/schema/mount/prefix must re-converge idempotently before service resumes. **Rejected.** |
| **Self-serve restore from `deleted`** | A self-serve path from soft-delete erodes the operator gate the packet pins and the purge sign-off behind it; restore is operator-assisted, best-effort, no SLA, or it is nothing. **Rejected.** |
| **A `tenant_grace` side table / parallel state column for this lifecycle** | Forks the lifecycle across rows — drift by construction; the record carrier is `tenants.status` (D4). **Rejected.** |
| **Notice copy pinned in this ADR** ("reasonable defaults") | Legal is uncertified (sequencing ruling, verbatim). Pinning strings here would ship uncertified copy with this ADR's authority behind it — the exact failure the ruling forecloses. **Rejected; permanently out of this file.** |
| **SMS / push / IM / in-app-store promotion as "just more notice"** | ADR-030 defers all four; the packet admits none; channels closed at D6. **Rejected.** |

## Consequences

- **The `tenants.status` vocabulary widens** — one new value; the consuming build lands the migration (`000048`) with the model change in the same commit (Go-first). `abandoned`, `suspended`, and Stripe's `past_due` remain disjoint; nothing existing is re-typed.
- **The journey workflow gains a lifecycle-timer family** (T+30, T+60, T+90-request, six notice dispatches) — durable, blocked-on-human purge, re-request on bounded cadence. Operability: the workflow now holds the tenant's irreversibility clock; runbooks for operator sign-off and for the re-request cadence are owed by the consuming build.
- **Money never appears in the record** — mask-only rows throughout; the lifecycle is auditable without a single PAN, amount, or subscription id.
- **Cost accepted:** two new sweeps and a blocking purge gate per tenant per lifecycle; indefinite retention of dormant slugs and data post-T+90 if no sign-off is recorded (deliberate — preservation beats destruction); six unrenderable notices per lifecycle until legal certifies copy (fail-closed by design).
- **The billing surface carries a banner** whose rendering and copy remain product/frontend work; this ADR unblocks nothing on that surface's behaviour.
- **Trust assumptions:** the confirm seam (ADR-012a D5/D6) reports faithfully or fails closed (D2); the audit carrier commits or the transition does not happen (D9 — ride-along obligation for the build, the ADR-012a D8 pattern); the operator sign-off act is honest — the platform records it, it does not verify the operator's diligence.
- **Enforcement surfaces:** at this cut, the gates are the doc-integrity gate and the ADR-review-integrity gate (this file). After acceptance, enforcement moves to the consuming build: its test suite (every D-refusal path, one audit row per transition), the frozen-machine guards, the migration's CHECK vocabulary, and the operator runbook as the only purge unlock. No enforcement exists at HEAD; none is claimable.

## Deferred

| ID | Item | Owner | What it blocks | Trigger to revisit |
| --- | ---- | ----- | -------------- | ------------------ |
| D-1 | **Notice copy** — legal certification of all six notice bodies (T+0/T+7/T+15/T+27/T+57/T+87); **blocked by the sequencing ruling verbatim: legal skipped; notice copy remains uncertified; this ADR does not unblock copy.** Required-content shape (D6) is all that exists. | **product** + **legal** | Any dispatchable notice; the build's dispatch gate refuses uncertified/empty bodies until this closes | legal certification lands, recorded in the consuming ticket + this ADR by amendment |
| D-2 | **The deleted-restore landing state and operator procedure** — which single edge re-enters service (`deleted → active` vs via re-provision), the runbook, and who may sign. The packet pins the preconditions only (D5); this ADR refused to invent the rest. | **product** + **backend-lead** + **security** | The `deleted → restore` leg's implementation | first restore rehearsal or the consuming build's design pass, whichever first |
| D-3 | **The renewal-side confirm invocation** the renewal cycle binds for the `active → past_due` trigger (the SaaS lane's attach/swap call for renewal vs any other seam call), and its refusal-class mapping. At HEAD that invocation does not exist. | **backend-lead** + **product** | Wiring D2's trigger to a real seam call | `TKT-316h` dispatch + the consuming build's contract pass |
| D-4 | **Security's delete-path ruling** — dispatched in parallel with this cut (2026-11-14, session dispatching brief); **not awaited here and not restated** — its rows **carry once filed**; this ADR's D7 gate and D5 preconditions stand regardless, and the security half's ACCEPT at review is a hard gate on the purge leg's shape. | **security** | The purge leg's review-half ACCEPT; the operator sign-off runbook's threat model | filing of the security ruling rows |
| D-5 | **`TKT-316h` dispatch / SaaS lane** — the confirm seam this lifecycle fires on lives in the SaaS/subscription lane; its dispatch, and the D-4-adjacent wiring, remain the user's ruling. | **user** (dispatch ruling) | Any real `past_due` entry in production | `TKT-316h` dispatch ruling |
| D-6 | **The `000048` migration** — `past_due` widening, status CHECK vocabulary, Go-first chain, same-commit model + SQL. | **database-lead** (chain) + **backend-dev** (build) | The lifecycle persisting a `past_due` value at all | consuming build dispatch |
| D-7 | **ADR-030 acceptance** — the email carrier and the banner's ADR-030 footing are `reviewed`, not accepted; acceptance is the user's alone. If ADR-030 changes at acceptance, D6's channel binding re-binds (anchors and fail-closed dispatch survive). | **user** (acceptance) | The notice carrier's final shape | ADR-030 acceptance act |
| D-8 | **SLA-attestation price and dedicated-support offering** — price `verify` (study-gated, Enterprise negotiated-only); dedicated support is product D-16, an offering ruling not given. Neither is coupled to this lifecycle; the time-box couples one constant only (D8). | **product** | nothing here — both are out of this ADR by D10 | verification-cost study landing; product's D-16 offering ruling |
| D-9 | **"No money moved ⇒ no refund semantics"** — product's sentence routed for user confirmation **with legal**; this ADR records the routing and asserts no refund policy of any kind. | **user** + **legal** | any customer-facing refund statement for the grace window | user + legal confirmation, recorded |
| D-10 | **The 7-day whole-window re-anchor** — the user's to rule at this ADR's review (D8); if re-anchored to the 30-day variant, this ADR gains a dated appended row (never a rewrite). | **user** | D8's constant | this ADR's review |

## Not decided (by this ADR, ever)

Notice copy strings; the dedicated-support offering; the SLA-attestation price; any numeric price; any Stripe artefact; the SaaS lane's scope; the billing page's detailed behaviour; AT page text; the refund policy (D-9); the deleted-restore landing shape (D-2); the renewal confirm mapping (D-3); ADR-041c / ADR-041d bytes; the ADR-008a custody ceiling; ADR-030 acceptance; acceptance of this ADR (the user's alone).

## References

- `docs/adr/ADR-011-tenant-provisioning.md` — `:5` (Status accepted); `:25-36` (lifecycle diagram); `:246-258` (`AllowedTransitions` source-of-truth text + transitions); `:255-257` (`suspended → active` / `suspended → deleted` / `active → deleted`); `:76-79` (wizard reap); `:316-328` (deletion / retention / hard-delete workflow)
- `docs/adr/ADR-002-temporal-workflows.md` — Temporal, durable timers; `:41` (`csprng-onboarding` namespace row)
- `docs/adr/ADR-012a-plan-registry-and-subscription-mechanics.md` — `:90-104` (D5/D6 — the confirm attach/swap seam; corroborating telemetry; confirm-time sanity check); `:112-119` (D8 — refusal-class vocabulary, mask-only audit); `:98-104` (corroborating-telemetry rule, restated here for `past_due`)
- `docs/adr/ADR-012-premium-feature-gating.md` — `:89-93` (D6 — audit obligations; carrier named at HEAD; refusal-ambiguity invariant)
- `docs/adr/ADR-030-notification-subsystem.md` — `:3` (Status `reviewed`); `:151-152` (D2 — email MVP; in-app store / SMS / push / IM deferred); `:60-75` (D5 — fail-closed at dispatch discipline); acceptance is the user's alone
- `docs/adr/ADR-041-tenant-admin-journey-transport.md` — `:101` (D6 — fail-closed failure shape); `:173` (D11 — webhook lanes; corroborating telemetry); `:139` (D9 — `/tenant-onboard/billing` surface row); `:157-227` (D10/D12 — platform-lane rows, initial integration set)
- `docs/adr/README.md` — lettered-sibling rule; review loop; rubric and round cap; Audience requirement
- `docs/tickets/TKT-049-tenant-journey-impl.md` — `abandoned` reap (Decision log, 2026-09-12 row); frozen machine carrier; TKT-049 is **done**
- `docs/sessions/2026-11-14.md` — `:266-277` (Product ruling packet, verbatim); `:250-257` (time-box coupling ruling, option (b)); `:272` (grace-lifecycle rulings, verbatim); `:276-277` (time-box facts + flagged ambiguity, verbatim)
- `docs/sessions/2026-11-12.md:947` — P3 relationship-grandfathering pack ("relationship only; re-opens only at user re-ruling; meters untouched")
- `docs/architecture/migration-policy.md` — Go-first chain (binding on the consuming build; this file writes no SQL)
- `apps/core/internal/journey/contracts_draft.go:70-76` — the frozen `AllowedTransitions` (read-only citation; changed only at the consuming build)
- `apps/core/internal/journey/provision_workflow.go` + `provision_workflow_executor.go` — the journey workflow this ADR names as timer owner (read-only citation)
- `apps/core/migrations/000047_provider_activation_outbox.up.sql` — HEAD migration tip; `000048` owed
- `docs/architecture/monetization.md` — prose reference only (no number from it is binding; pricing is product's, everywhere)

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |

*At cut, no review has occurred. `Status` is `proposed`; the review loop has not started. Acceptance is the user's alone — no agent sets `accepted`.*

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-14 | Cut ADR-011a (`proposed`) as the named vehicle carrying the 2026-11-14 Product ruling packet's grace-lifecycle rulings, extending ADR-011 additively via the lettered-sibling rule — never editing ADR-011's bytes; `past_due` entered from `active` only, on the confirm seam's failure surface only; four legs (T+0 dwell / T+30 de-provision / T+60 soft-delete via the HEAD `suspended → deleted` edge reused verbatim / T+90 purge under a recorded operator sign-off gate); six anchored notices (channel-closed, copy blocked on legal by the sequencing ruling); reactivation payment-gated on all legs; timers owned by the journey workflow; carrier = `tenants.status` widening, migration `000048` owed; audit mask-only, one row per transition; the journey/first-admin time-box inherits 7 calendar days (UTC) at this cut as THE named inheritance point. | (1) The packet rules an ADR-011-class amendment owed and defers "lettered sibling / fresh ADR" to the architect — the lettering rule (`docs/adr/README.md`) and corpus precedent settle it for the sibling. (2) The sequencing ruling unblocks this cut now, in parallel with the security lane, with legal skipped — so notice copy is pinned as shape only and the purge gate is recorded now rather than at some later close. (3) The time-box coupling is forward-coupled to this ADR's landing or it lands nowhere; D8 records it verbatim, including the unresolved whole-window vs first-threshold reading, which is the user's to re-anchor at review. (4) Fail-closed order everywhere: timers refuse, reactivation checks refuse, purge refuses on unreadable preconditions and on absent sign-off, notices alert rather than skip — the lifecycle's irreversibility is never reached by an automated guess. | Fresh number (orphans the extension from its machine; `000048` reserved for the migration); webhook-driven entry (refused by the packet; corroborating telemetry only); purge on an automated timer (rejected at D7); reuse of `suspended`/`abandoned` as the dwell state (namespaces are disjoint by ruling); a `tenant_grace` side table (forks the lifecycle); notice strings in this ADR (legal uncertified — refused) |
