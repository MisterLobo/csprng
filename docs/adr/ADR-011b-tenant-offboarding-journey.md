<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-011b: The tenant offboarding journey

- **Status:** draft
- **Tags:** architecture, backend, security
- **Date:** 2026-11-19
- **Linked ticket:** none at cut — the consuming build lane is cut only after acceptance by the user's explicit ruling (the ADR-049 discipline applies verbatim). This ADR is design-only; no dispatch is implied by it or by anything it links.
- **Author:** Supervisor (2026-11-19 session) · **Reviewers:** architect (the cross-parent binding and review halves owner — `ADR-001` key posture, `ADR-002` namespace discipline, `ADR-011/011a` machine authorship, `ADR-045` retention carriage) · `backend-lead` (buildable half — the two sweeps, the FSM extension at the consuming build, the CAS guard pattern, handler guards, test surface) · `security` (purge gate — escrow-then-destroy reuse, dual-control, the D9 signoff loci, the refusal-class and audit-row invariants). The author may not grade its own halves; no agent sets `Status: accepted`.
- **Parents:** `ADR-011` (`accepted` — `:254` `active → suspended` "Admin action or payment failure"; `:255` `suspended → active`; `:256` `suspended → deleted`; `:257` pre-excluded "`active → deleted`: Admin delete action (soft-delete)") · `ADR-011a` (`accepted` 2026-11-14 — the grace-lifecycle extension; `:170`, verbatim, "this lifecycle never deletes from `active`"; D7 purge gate `:213-221`; D9 signoff classes `purge_signoff`/`restore_accepted`/`restore_refused`) · `ADR-001` (accepted — escrow posture `:108-109`; Posture O ruling 2026-11-14) · `ADR-024` (accepted — per-tenant `DROP TABLE` idiom `:39`) · `ADR-045` (accepted 2026-11-13 — platform-wide privacy/retention shape, never values; `retention_config` carrier deferred at D-1 `:23`; erasure-always-wins D4 `:107-116`; tenancy-expiry tombstone class `constrained`, `:141`) · `ADR-036` (draft — the offboarding → directory-tombstone obligation at D1 and Deferred row 8).
- **Sibling form:** lettered sibling of `ADR-011`, carrying forward the ADR-family discipline: ADR-011 and ADR-011a are byte-frozen; nothing accepted moves; the combined machine carries a new family of edges **inside this new record**, not by editing them.

## Purpose

The tenant lifecycle at this corpus has no exit that a departing customer travels honestly. Today's corpus:

- enters-and-exits — the wizard-and-grace machine (`ADR-011`, `ADR-011a`): `pending → … → waiting_for_payment → … → active → past_due → suspended → deleted → purge` (Half-2), plus Half-1 (`→ provisioning → active`). **No offboarding legs exist anywhere.**
- For tickets at HEAD, customer-initiated offboarding does not exist at all — nothing in the tracked tree carries the concept for a *customer*, only for internal ceremonies (`apps/core/internal/openbao/rotation.go:151-189`, `:167-174` — `OffboardCeremony` destroys per-org/provider keys; `docs/tickets/TKT-124-l2-tenant-root-key.md` `:36`, `:53`; `docs/tickets/TKT-051k-tenant-audit-signing-key-lifecycle.md` `:18`).
- The corpus's one hard `active`-exit rule is a prohibition (ADR-011a `:170`) and a pause (`active → suspended`, ADR-011 `:254`), never an offboarding leg; retention is carried nowhere as an operational journey; the purge gate exists but always behind an operator-fired suspension that never arises naturally for a departing-but-willing tenant.

This ADR rules **the tenant offboarding journey once**:

1. — the new statuses, the edges between them, the corroboration law at each edge, the audit-row vocabulary carried, the restore path, the purge posture, and the carrier binding.
2. — the retention discipline (ADR-045 shape; never values at this cut) as the controlling law for the dwell between `deprovisioned` and `deleted`.
3. — the boundaries this ADR never crosses: booking/saga (`ADR-007/ADR-002`), the founder-lane perimeter (ADR-027a), the platform's privacy/erasure-always-wins discipline (ADR-045 D4), and the grace lifecycle byte (`suspended` is never re-ruled here).

Why now: the corpus owes this leg one way or the other — customer-initiated departure is currently a product-seller's dream operationally backed by zero ADR rows, and the offboarding tombstone obligation at `ADR-036` `:173` Deferred row 8 is orphaned awaiting its carrier. Without this ADR, the next corpus fork names a second offboarding model on someone's own initiative.

## Audience

- **architect:** owns the cross-parent binding (`ADR-011` frozen machine stays frozen; `ADR-011a` byte-frozen authority over the grace lifecycle and the D9 class registry; `ADR-001` escrow-then-destroy posture reused verbatim; `ADR-045` retention classes carried as law, never re-rules; `ADR-002` namespace; `ADR-041d` projection; `ADR-036` tombstone obligation inherited here). Reviews the per-edge corroboration laws (the ADR-011a restore `row 17` and purge `row 18` boundaries especially) for reachability under those parents.
- **backend-lead:** owns the buildable half — the two `sweep`s (export-window expiry; retention horizon), the FSM extension at the consuming build (Go-first: `PublicModels()`/`TenantModels()` registration → `migrate diff` → same commit), the CAS guard pattern on `tenants.status` at every new edge, the `contracts_test`-equal-set pin update, handler guards, and the two test surfaces named at D7 below.
- **security:** owns the fail-closed half — the refusal classes at every new edge; the dual-control sign-off for `purge` reuse from ADR-011a D7, never a new ceremony; the D9 class loci carried, never re-minted; the `restore` leg — the exact sign-off evidence and the probe set (`schema-exists ∧ key-material-exists ∧ workflow-terminal` all fail-closed, any unreadable ⇒ refuse).
- **product (owner, at the consuming build):** the **offboard-confirm shape** (two-key: champion-only vs champion+sponsor vs operator-only for compliance class), the **export SLA window** value, the **offboard-cancel window**, the **retention class attribution** per data class (`ADR-045` D5 classes), the **per-class retention horizon values** (the values themselves are product's; never invented here), the **restore-accept story** vs external customer of a departed org (adjudicated by product; never re-ruled).
- **database-lead:** the migration chain owner at the consuming build (new `tenants.status` values `offboarded`, `deprovisioned` — enum widening; `tenants_status_journey_chk` DROP+re-ADD; registration per `docs/architecture/migration-policy.md` Go-first rule).
- **project-manager:** owns the README index row at cut (in this same commit).

## Context — measured at HEAD at this cut, 2026-11-19

- The `REGRESSION` surface: staff-board has nothing anywhere for tenant-customer offboarding. `git grep -in -E 'offboard|offboarded|offboarding' -- 'apps/**' '*.go' '*.cs' '*.ts' '*.tsx' '*.proto' '*.sql'` at HEAD → **only hits are the crypto-ceremony hits under `apps/core/internal/openbao/`** (key-destroy ceremonies), none of which is a tenant-lifecycle journey transition: `apps/core/internal/openbao/rotation.go:167,174,176-189` (`OffboardCeremony` — key destroy, dual-control approvers, `Execute`, audit closure), `apps/core/internal/openbao/doc.go:22` (key-destroy reference). No offboarding token exists in `contracts_draft.go:40-76` (`AllowedTransitions` is five-row; offboarding rows are absent; the `TenantStatus` type (`:40-66`) names seven members, none of them an offboarding state).
- `git grep -in -E 'deprovision|deprovisioned'` over the tracked tree at this HEAD → hits are all **prose** (`docs/`) and all scoped to the purge/delete path (or crypto-ceremony dual-control at provider scope); nothing like a tenant-state token appears anywhere.
- `docs/architecture/tenancy-data.md:45-50` — the tuple `tenant_id ⊂ org …` — offboarding is mentioned only as the crypto-ceremony name there, scoping the org/provider variant, never the tenant-customer journey.
- `docs/architecture/key-hierarchy-lifecycle.md` — offboard ceremonies (org/provider keys; §5.3 `:278`) — re-wrap-vs-destroy discipline language, never tenant-lifecycle tokens or journey framing; `:292,:405,:407` name the ceremony actors and the ≥2-approver rule; the `OffboardCeremony` reused pattern for the terminal destroy step carries this lineage, cited never re-invented.
- `docs/adr/ADR-045-data-privacy-and-retention.md` — the platform's retention law at HEAD: `D3` `:94` (banded `[floor, ceiling]` per class; hard platform floor; hard legal ceiling; absence of config row ⇒ refuse; every read off the `retention_config` carrier), `D4` `:107` (erasure-always-wins vs retention; `constrained` classes owe named exceptions), `:141` (tenancy-expiry tombstone class, `constrained` — "offboard tombstone expiry horizon; audit of the offboard never erased (owner product/legal; trigger: D-2 ruling)"). The offboarding journey **must** carry the tombstone; this ADR cites those classes by line and never re-rules them.
- `docs/adr/ADR-011a-tenant-grace-lifecycle.md` — the carrier ruling at D4 `:176` ("one lifecycle, one carrier"); the purge gate at D7 `:213-221` (escrow-then-destroy, dual-control, operator sign-off, never a timer alone); D9 classes `purge_signoff` / `restore_accepted` / `restore_refused`; `:170` (the closed-world `INVALID_TRANSITION` guard discipline reused verbatim); two timers only (`pending_accept` window + `past_due` cycle); `waiting_for_payment` carries **no** timer.
- `docs/adr/ADR-027a-saas-bootstrap-on-tenant-origin.md` — the SaaS-lane admission class (founder never tenant-scope; `CompleteTenant` at ADR-027a D3/F-A): the founder's offboarding act is governed by ADR-027a's own perimeter; nothing in this ADR widens that path.
- The `ADR-036 D1` obligation (`docs/adr/ADR-036-tenant-directory.md:35`, verbatim): "**Offboarding is in this clause:** tenant offboarding, tenant deletion, and lawful erasure … MUST tombstone or remove the directory entry as part of the same flow" — relayed at Deferred row 8 `:173` to "Offboarding/erasure flow build" — no parent ADR is named as owner. ADR-011b carries it inherently.
- `ADR-036 Deferred row 8` — owner backend-lead + database-lead; trigger = the offboarding-journey consuming build. This ADR is the carrier.

## Decision — the offboarding journey, pinned by addition

Numbered decisive rows; every non-decisive item is Deferred with owner and trigger. Nothing re-rules any accepted parent.

### D1 — The journey and the statuses

The tenant's departure — voluntary customer offboarding (out-of-dunning) or operator-initiated out-of-band compliance offboarding (not via `past_due`) — rides a five-state journey inside the same `tenants.status` carrier:

```text
  active  --offboard-confirmed-->  offboarded
  offboarded  --offboard-cancel-->        active        (within the export window)
  offboarded  --export-window-expired-->  deprovisioned (de-provision compute, archive data)
  deprovisioned --restore_request-->      active        (restore from archive; within retention horizon; fresh TRK/KEKs)
  deprovisioned --retention-expired-->    deleted       (retention horizon per D3 class bands, ADR-045 D5)
  deleted     --purge-signoff+tri-read--> terminal      (escrow-then-destroy, ADR-001 reused; purge is NOT a tenants.status value)
  deleted     --purge-refused-->          deleted       (stays; retry late, never leaks data)
```

New status tokens: `offboarded`, `deprovisioned`. They land **once per consuming build** under the Go-first migration discipline; `purge` is **the terminal state at the end of this journey** and is never a `tenants.status` value of a live row — the purge run ends at `deleted` with the audit row written, or at `deleted` with the purge marker recorded; the tenant-row lifecycle terminates per ADR-011a's `purge → no edge back` discipline.

`pending`, `pending_accept`, `waiting_for_payment`, `past_due`, `suspended`, `abandoned`, `deleted`, `wizard_in_progress`, `provisioning`, `provisioning_failed`, `suspended`, `active`, `provisioning` — **all byte-frozen and unaffected** by this cut. `purge` is not minted here either: it rides the ADR-011a machinery (`restore` class and the escrow-then-destroy run), cited never re-invented.

### D2 — Branch entry corroboration law

`active → offboarded` requires **one of two mutually exclusive law classes** — never a bare request:

- **Class S — self-initiated (tenant champion):** two authenticatable confirmations of the offboarding intent from distinct champion identities (`tenants.users` rows with tenant-admin role; registration token paths reused per ADR-041/ADR-027a's accept discipline); the **offboard confirm** is the single step that destroys nothing yet — it opens the export window and never changes the tenant's service posture for reads.
- **Class O — operator-initiated (compliance):** one or two Operator sign-offs (SNS single-operator for commercial contractual exit; two-operator for compliance-class per ADR-001's `:108-109` escrow-then-destroy shape — never fewer than two). Operator-initiated offboards do not owe a customer-supplied attestation; they DO require operator login + audited operator-confirm at the same disposition the purge requires.

**Who may cancel:** `offboarded → active` — the same class that initiated may cancel, before the export window closes. After expiry (`→ deprovisioned`), restore is a fresh route within the retention horizon, never a byte rollback — fresh TRK/KEKs minted at restore (D9 item 8). Either way, the cancel writes audit rows via ADR-011a D9 classes (mask-only `(tenant_id, class, effect, verdict)`; no freeform) and the pre-offboard audit line is preserved.

### D3 — Export window and the dwell law (the governing law for the dwell)

- The **export window** starts at the offboard confirm. Window length is a product-owned value at the consuming build (typical class: 7–14 days) — never pinned here.
- During `offboarded`, the tenant's mutating actions are refused at the edge (marketplace and integrations enter read-only). Reads continue (tenant champion can pull entire export + audit trail).
- At window expiry, the `offboarded → deprovisioned` transition fires on the **journey workflow's own timer** (`ADR-002 :41` namespace `csprng-onboarding` — never cron; never a per-tenant goroutine). If the export hasn't completed by expiry, the **export payload is sealed at the last coherent snapshot before tear-down begins** and written to the sealed class (ADR-001 wraps); the tenant's lawful export obligation receives a pre-tear-down download link transmitted to the champion's last-known contact (mask-only email). Export failure IS `deprovision` proceeds — never a liveness failure that leaves compute and PII warm.
- `deprovisioned → deleted` fires on the **retention horizon** — the ADR-045 banded class `[floor, ceiling]` for the tenant's longest live class (typically financial class for B2B SaaS); `erasure-always-wins` beats retention for an unconstrained class: if a DSAR/consent revocation arrives mid-dwell, erasure fires immediately (`ADR-045 D4 :107`); the class matrix names one row binding enough to refuse any extension, never an heuristic exception.
- If the tenant's data class needs its own retention horizon (consumer-facing marketplace artifacts recorded at the market seam), the per-class anchor always applies. Never a flat horizon for every class.

### D4 — The state carrier

`tenants.status` remains the one carrier of record (ADR-011a D4 `:176`). No parallel column, no shadow table, no event-sourced log, no `offboarded_at`-style shadow timestamps that need a second source of truth. The offboarding obligation rides the workflow epoch (`offboard-{tenants.id}` in `csprng-onboarding`) for the whole journey and owns all timers — there are never two phase-2+exit carriers disagreeing at once.

D3's exclusion: anything outside the journey's edges refuses as `invalid_transition` (409 `{"code":"invalid_transition"}`, `contracts_draft.go:223`; `errors.go:17`). The combined machine (Half-1 + Half-2) — its `AllowedTransitions`-eligible edges are byte-frozen at HEAD — is never widened at this cut. The offboarding edges ride a **Go-first additive migration** at the consuming build: new tokens registered in `PublicModels()` first, `AllowedTransitions` widened in the same commit, then a `migrate diff` generated SQL adds the CHECK arms unchanged re-ADD; never hand-written SQL for dev.

### D5 — The audit envelope

One mask-only audit row per transition **and per refusal** (ADR-011a D9; ADR-012 D6). Rows ride the platform's pre-registered classes (`ADR-011a D9`): `offboard_requested` (new class — minted at the consuming build by ADR-011a D9 discipline, never by this ADR's text), or `operator_offboard_confirmed` for Class O; every export window close writes rows; every restore seal (accepted/refused) writes rows; every destroy writes rows. No `slug`on the row, mask-only; `(tenant_id, transition-class, verdict)` carries `"verdict"` only. Offboarding never emits a PII-circumstantial row.

### D6 — Fail-closed refusal classes; engine-down affordance

Unlisted edge ⇒ `invalid_transition`; undecidable corroboration evidence ⇒ remain + alert + one audit row; engine-down at any leg of this journey ⇒ the transition refuses visibly — nothing ever half-advances; pages render an ADR-041 D6 recovery affordance; zero writes ever land partial. `deprovisioned → deleted` never fires without the retention horizon having elapsed or a DSAR erasure request — never another timer, never a hunch, never a cleanup job's tick.

### D7 — Reuse, never re-invent

- `purge` — the ADR-011a D7 escrow-then-destroy shape is **not a new ceremony**; it is this journey's terminal step at `deleted` — the same escrow (AES-256 inside OpenBao Transit) per ADR-001; the same ≥ 2 approvers from ADR-001's `5.3` Org/provider offboard ceremony and `≥2 approvers` rule (classes named at ADR-011a `:239`); the same `purge_signoff`/`restore_accepted`/`restore_refused` loci at `public.platform_audit_log` (no-CHECK; ADR-011a D9 round-2). Evidence arrives as rows from the journey workflow and rides the existing `(class, verdict)` mask — no new columns.
- `OffboardCeremony` — the dual-control destroy machinery at `apps/core/internal/openbao/rotation.go:151-189,:222-231` (where/when the `Execute` destroys all TRK/KEKs) is cited as the **primitives to reuse at the consuming build**; nothing in this ADR changes its signature or its discipline, and a `CreateRestoreSnapshot` helper (a net-new read-only carrier for the export) is named as the only new machinery permitted in-tree — never a new ceremony shape, never a `kek_destroy` path with partial subsets.
- The ADR-036 D1/D-row-8 obligation — tombstone directory entry — is satisfied as **an internal side effect** of this journey's `offboarded → deprovisioned` and `deleted → purge` edges (the entry is carried to tombstone at commitment time of the tombstone itself inside the shared transaction; the export window never "qualifies" a directory entry; the entry is never forgotten).

### D8 — Scope fence

- Booking/saga (ADR-007/ADR-002) untouched — never a peer of a saga.
- The SaaS/founder lane (ADR-027a) untouched — the founder is never tenant-scope; offboarding of that lane is governed by ADR-027a's own perimeter discipline.
- `pending_accept` boundary (Half-1/Half-2 per ADR-011a D11) unaffected.
- `waiting_for_payment` untouched — the Half-2 payment-gate leg remains the only payment lane; no offboarding edge enters or exits `waiting_for_payment`.
- This ADR cuts zero tokens directly — it **requires** them to land once at a Go-first consuming migration (`offboarded` and `deprovisioned` at D1; `purge` stays ADR-011a's property, never keyed as a `tenants.status` value).
- The `past_due` / `suspended` lanes untouched — offboarding out-of-band of them never enters them; any offboarding event never converts to a payment-grace row; the two-timer budget of ADR-011a is unaffected.
- The marketplace / directory (`ADR-036`) tombstone IS owned here (D7 bullet 3) — this ADR carries the obligation; its build rides the same consuming ticket.

### D9 — Enforcement surfaces to land at the consuming build (named now)

1. A `contracts_test` equal-set pin over the offboarding edges plus the existing Half-1/Half-2 table; unlisted edges refuse as `invalid_transition`.
2. `TestGuardExclusionExhaustive` — each new edge, both directions, exhaustively passes-and-refuses at the right predicate.
3. CAS parallel-write test — exactly one winner per transition commits; the loser's outcome is refusal + audit-only.
4. Refusal-zero-writes test — zero `tenants.status` writes on refusal + exactly one refusal audit row. **Unimplementable until the D4(vi) shared-transaction seam ships (named at ADR-049's build obligations); a build blocker for the consuming ticket.**
5. Export-window byte layout — a PII-grep over workflow arguments/results for the export payload; sealed-class rows must pass round-trip bytes through staging, never live.
6. Tombstone assertion test — the directory endpoint refuses reads for an offboarding tenant from the commitment instant; a rollback of the flow restores the entry with audit — never a silent pass.
7. Erasure-always-wins spot test — every `constrained` class's named exception is fixture-true; an unqualified `constrained` row = defect, compute as `always`.
8. The restore re-provision path — a restored tenant receives fresh TRK + KEKs; no byte rollback of destroyed key material; audit row written `restore_accepted` or `restore_refused`.
9. The `deprovisioned → deleted` probes — `WorkflowTerminal ∧ KeyMaterialExists ∧ SchemaExists` — any unreadable refuses; purge fires only after operator sign-off plus this tri-read proceeds green.

## Alternatives — rejected with reasons

1. **Reuse `suspended` at the operator's discretion** — rejected: silently re-styles a pause semantic with departure semantics; an operator-held pause and a customer-self-exit no longer distinguishable by status alone; ADR-011a `:138`'s `past_due` exclusion for operator action stays in force only for payment paths.
2. **Fold the journey into `ADR-011a`** — rejected: ADR-011a is the grace-lifecycle sibling. Mixing grace-lifecycle and offboarding transports one sibling with two journeys' worth of orthogonal legs, dual-control ceremonies, export authorities, and retention windows; edit-in-place of an accepted byte count would be mandatory there; lettered sibling is the correct shape.
3. **`deleted` with `offboarded_at` timestamp columns, no new state** — rejected: shadow timestamps violate ADR-011a D4's "one lifecycle, one carrier; no parallel state column" ruling verbatim; the workflow epoch would duplicate offboarding state and fork exactly there.
4. **Payment-first journey** — rejected: tying offboarding into the `waiting_for_payment`/`past_due` spine conflates departures with dunning; a customer departing over-irritated never entered the dunning law, and `suspended` is operator-held for that class too — offboarding on top would allow an incumbent-dunning offboard from mis-shaped user conduct, violating ADR-045's erasure-always-wins law posture.
5. **Escape purely via the escrow teardown** — rejected: escrow covers key material; no export SLA enforcement, no retention window, no restore lane; an export obligation with no export leg is a legal liability this cut forbids.
6. **Exportless offboard** — rejected: erasure law arrives at teardown with no expiry affordance to pull the data first; the sealed export row never occurs; the regulator/consent receipt named nowhere; the chain is built once at the consuming build for every class whose retention class is not recorded at HEAD. The export arc is where the lawful exit evidence lives; skip it and the entry path is unfalsifiable.
7. **Same ceremony for offboard as for dunning purge** — retained *shape deliberately*; not rejected — the purge is the same escrow-then-destroy run by design; conflation risk is the ADR controls it by naming every reused element, never silently merged, never expanded behind an operator-looking wrapper.

## Consequences

What becomes true:

- A third exit class exists for the tenant lifecycle (and one that is **never** a payment-failure-class event, never a TOS-compliance-class event): voluntary customer departure rides its own state row, its own two-timer-only budget (export window + retention horizon), and its own audit rows under ADR-011a's pre-registered classes.
- Every departure is lawful by default at teardown — the export SLA is a by-construction obligation before data deletion, the retention horizon is bounded by ADR-045's bands, erasure-always-wins is preserved, and restore within the window is a first-class lane.
- The ADR-036 D1 obligation closes itself by construction (the directory `MUST tombstone or remove the directory entry` branch ships with the journey's `deprovisioned` edge, never as a patch).
- The purge surface keeps all machinery bounded — never grows a second shape, never a new dual-control class.

What becomes harder / accepted costs:

- Two new statuses live on the status CHECK (bounded growth by the Go-first chain; explicit pin at D2). The migration discipline governs them strictly: Go-first, model-first, SQL generated by diff; never hand-written SQL.
- The export window and the retention horizon are product-owned values (advertising 7–14d class + per-class retention class assignments) — never pinned here by any agent; product rules them at dispatch.
- The refund/data-portability receipt class (an artefact of the export sealed into the `public.platform_audit_log` row) widens by the same classes ADR-011a D9 carries — no new class names; the export-exit audit includes `restore_refused` and `purge_signoff` rows.
- All offboarding paths refuse during `deprovisioned → deleted` window under a DSAR even at the 24h default-deny exception (ADR-026's TKT-180 exit edge covers). The exception wins because it always wins.
- `deleted → purge` fires only after operator sign-off plus the tri-read probe set is green — `WorkflowTerminal ∧ KeyMaterialExists ∧ SchemaExists`; any unreadable refuses (the restore-leg discipline reused verbatim from ADR-011a, never a fresh probe doctrine).

## Deferred

| # | Item | Owner | Blocks | Trigger |
|---|------|-------|--------|---------|
| 1 | The offboard confirm payload shape + the two-key champion allowance (two MAC structs?) | product + architect | `offboarded` carrier | the consuming build cut |
| 2 | Export SLA window default value | product | the export service | the consuming build cut |
| 3 | The per-class retention windows, per class, pinned against ADR-045 D5 classes | product + legal (via ADR-045's D-2 lane owning it) | every retention-horizon call | the consuming build's migration wave |
| 4 | The `export-receipt` surface and its sealed destination portal URL | backend-lead + product | restore&assert audit rows | the consuming build cut |
| 5 | Restore rehearsal — the offboarding-specific rehearsal (restore flows function) | backend-lead + security | `restore_accepted` roundtrip test | the first restore rehearsal or the first consuming build's design pass |
| 6 | Payment/legal-hold interlock — erasure-wins vs DSAR always-wins at the deleter seam | product + legal + security | every DSAR mid-deprovisioned | the consuming build |
| 7 | Offboarding purge rehearsal — the prod-principals-only evidence that a restore/destroy round completed green | security + backend-lead | dispatch gates | the consuming build's purge cut |
| 8 | `purge_signoff` authorization seat for offboarding class (producer-side operator plus compliance second-pair opt-in) | architect + product + security | offboarding purge | the consuming build's purge cut |
| 9 | Regulator-facing tombstone artefacts (for regulated verticals) | product + legal | the tombstone artefact (`purge_sealed`-style row) | jurisdiction at dispatch, never here |

## References

- `ADR-001-e2ee-key-hierarchy.md` — `:108-109` escrow-then-destroy; `:109 "Escrow failure aborts before DestroyTRK"`; dual-control invite at `≥2`; Posture O ruling 2026-11-14.
- `ADR-002-temporal-workflows.md` — namespace table row `csprng-onboarding` `:41`; opaque-envelope rule `:26-29`.
- `ADR-011-tenant-provisioning.md` — `:250` wizard→provisioning; `:246-258` (the FSM as printed, frozen); `:256` suspended→deleted; `:254` `active → suspended`; `:257` pre-excluded `active → deleted`.
- `ADR-011a-tenant-grace-lifecycle.md` — D7 purge gate `:213-221`; D4 `:176` carrier; `:170` the closed-world guard; D9 class loci `purge_signoff` / `restore_accepted` / `restore_refused` `:237-240`; stage pinned two timers only (`pending_accept` + `past_due`).
- `ADR-024-audit-trail-architecture.md` — per-tenant `DROP TABLE` idiom; offboard compliance reference.
- `ADR-045-data-privacy-and-retention.md` — D3 `:94` the banded retention law; D4 `:107` erasure-always-wins; tenancy-expiry row (D5/D6 class-row) `constrained` `:141`; ADR-045 `:323` "`DROP TABLE` on tenant offboard"; cited never re-ruled.
- `ADR-027a-saas-bootstrap-on-tenant-origin.md` — reviewed 2026-11-19; the founder lane scoped.
- `ADR-036-tenant-directory.md` — D1 offboarding tombstone obligation `:35`; Deferred row 8 `:173` — owner is the offboarding journey build.
- `apps/core/internal/openbao/rotation.go` — `OffboardCeremony` `:167-231`; §5.2 `doc.go:22`; cited never re-minted.
- `apps/core/internal/journey/contracts_draft.go` — `TenantStatus` type `:40-66`; `AllowedTransitions` `:70-76`; pinning byte-frozen at this cut.

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades this ADR on six criteria — A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure — house scale `A+·A·A−·B+·B·B−·C+·C·C−·D+·D·D−·F`, `B−` floor. The overall grade is the lowest half.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context | <A+..F> | <every tree-state reason cited with `file:line` re-verified at this cut 2026-11-19> |
| B — Goal | <A+..F> | <exits closed for customer departure; retention law carried> |
| C — Substance | <A+..F> | <each edge expressible at a seam named — or the named missing seam, owned in Deferred> |
| D — Alternatives | <A+..F> | <six listed at cut; each with a reason, none bare> |
| E — Deferred | <A+..F> | <every open item owned + trigger> |
| F — Exposure | <A+..F> | <absence of any route not fail-closed; the erasure-always-wins law intact> |

## Review record

| Date | Reviewer | Verdict | Notes |
| ---- | -------- | ------- | ----- |
| (cut 2026-11-19) | Supervisor (author) | draft cut | Not submitted; author grades nothing; submission to architect + backend-lead + security owed (user-observable next step) |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | ------------------- |
| 2026-11-19 | **ADR-011b cut (draft) — the tenant offboarding journey; `active → offboarded → deprovisioned → deleted → purge`; lane scope offboarding-only; reuses ADR-011a D7/D9 and ADR-001 escrow-then-destroy** | The user's ruling 2026-11-19 (verbatim as recorded at `docs/sessions/2026-11-19.md`): "cut the design spec for now in ADR-011b no review yet with your recommendation + understanding" and later "ADR-011b as tenant offboarding journey." The recommendation shaped here is the author's; nothing in this cut has been ruled over. A designed offboarding leg closes three named corpus debts: the ADR-036 D1/D8 tombstone obligation (`docs/adr/ADR-036-…:173` row 8) — orphaned with no owner; the payment-failure-only scope of ADR-011a for customer-initiated offboarding at class O; the "instance offboard ceremonies exist, the tenant-customer journey none" asymmetry §5.1/§5.2 explicitly names and never delivers (`docs/architecture/key-hierarchy-lifecycle.md:278-296`). The boundary is recorded exactly here: the journey is auto-trigger-free (operator or multi-confirm), the export SLA lands before the teardown, retention classes ride ADR-045 bands (shape-only), and purge is escrow-then-destroy reuse of ADR-011a/ADR-001, never a fresh ceremony. | Reordering lane (rejected — `suspended` meaningful only for operator action or payment-failure; erasing the offboarding move would require re-defining operator-held TOS status semantics fleet-wide, which ADR-011a `:138`'s `past_due` exclusion forbids for the payment class at the operator-action leg); consuming build discovers it by doing (rejected — the re-discovery cost is an offboarding law invented outside this cut ADR and outside review); repooling offboarding into ADR-011a (rejected — lettered sibling rides beside the carrier strictly per the lettering discipline). |
