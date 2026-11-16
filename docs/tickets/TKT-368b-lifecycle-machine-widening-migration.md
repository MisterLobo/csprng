<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-368b — Lifecycle machine widening + migration (child of TKT-368)

- **Type:** feature
- **Priority:** P3
- **Tags:** database, backend, security
- **Status:** draft
- **Responsible agent:** database-lead (chain co-owner) + backend-lead (dispatch pointer moves at dispatch)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); (pending) database-lead (migration chain); (pending) backend-dev (implementation); (pending) backend-testing; (pending) QA; (pending) backend-lead (code review, A floor); (pending) database-lead (co-review); (pending) closer
- **Created:** 2026-11-16
- **Parent:** [TKT-368 — Tenant grace-lifecycle Temporal family (ADR-011a)](TKT-368-tenant-grace-lifecycle-temporal-family.md)
- **Linked sessions:** `docs/sessions/2026-11-16.md`
- **Linked ADRs:** [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) (accepted; D3/D4/D9/D11 binding here) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) (accepted; `:246` carrier; `:255-257` HEAD edges) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) (D6 audit carrier) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) (confirm seam) · [ADR-004b](../adr/ADR-004b-tenant-admin-journey-perimeter.md) (phase-2 perimeter) · [ADR-027](../adr/ADR-027-two-origins.md)
- **Linked tickets:** TKT-049 (done) · TKT-316h (draft) · TKT-368a/c/d/e/f (siblings)
- **Depends on:** nothing in-family (368a ∥ 368b). **No dispatch until the user rules it.**

> **Priority justification (P3).** Enabling work on an accepted decision (ADR-011a accepted 2026-11-14) — the machine must be widened before any timer, notice, reaper or purge leg can fire. Not P2: the widening alone serves no tenant; it un-blocks siblings. Not P4+: accepted-decision build work with named consumers.

## Goal

The frozen machine is widened, additively, to carry the ADR-011a machine — the four persisted tokens byte-equal `pending`, `pending_accept`, `waiting_for_payment`, `past_due` — with the `AllowedTransitions` extension (every edge named in ADR-011a D3/D11 with its fail-closed guard), the `StatusPending`/`StatusPendingAccept`/`StatusWaitForPayment`/`StatusPastDue` constants, and the **Go-first** migration that widens `tenants_status_journey_chk` via **additive DROP + re-ADD in the same commit as the model** (never hand-written SQL for dev) — plus one mask-only audit row per transition and per refusal wired at the transition seams per D9. No Stripe anything; no state is reachable until dispatch + (368a) wiring; no payment gate is opened.

## Background / context (measured at cut, 2026-11-16, HEAD `2db94b6c`)

**The frozen carrier at HEAD — quoted verbatim** (`apps/core/internal/journey/contracts_draft.go:70-76`):

```go
// AllowedTransitions is the frozen state machine (documentation value;
// enforcement is a SQL CHECK + handler guards in the impl slices).
var AllowedTransitions = map[TenantStatus][]TenantStatus{
	StatusWizardInProgress:   {StatusProvisioning, StatusAbandoned},
	StatusProvisioning:       {StatusActive, StatusProvisioningFailed},
	StatusProvisioningFailed: {StatusProvisioning},
	StatusActive:             {StatusSuspended, StatusDeleted},
	StatusSuspended:          {StatusActive, StatusDeleted},
}
```

The status-binding CHECK — `tenants_status_journey_chk`, seven frozen values incl. `provisioning_failed` and `abandoned`, created at `apps/core/migrations/000006_tenant_journey_checks.up.sql:82-99` (the `IF NOT EXISTS … ADD CONSTRAINT … CHECK (status IN ('wizard_in_progress','provisioning','active','provisioning_failed','suspended','deleted','abandoned'))` block). `tenants.status` is the lifecycle carrier (ADR-011 `:246`); there is no other status column.

**Token absence at HEAD (re-measured 2026-11-16):** `git grep -in -E 'pending_accept|invite_accepted|admin_wizard_in_progress|waiting_for_payment'` ⇒ zero hits; `past_due` appears only as Stripe subscription telemetry vocabulary (`apps/core/internal/payments/subscription_port.go:38` `SubscriptionPastDue`, `plan_confirm_saas.go` corroboration references) — **never a `tenants.status` value**; no CHECK, model, constant, or projection knows it as lifecycle state. The four persisted tokens are **byte-equal**: `pending`, `pending_accept`, `waiting_for_payment`, `past_due`.

**Migration head at cut:** `ls apps/core/migrations | tail` ⇒ tip `000051_plan_manifest` (`000051_plan_manifest.up.sql`); `000048` is pre-reserved by the in-flight TKT-316h draft (`docs/tickets/TKT-316h-saas-connect-subscriptions.md:30,44,62,76`); **the widening number lands at land-time only and is never pinned** (ADR-011a D4) — the next free number is whatever remains when this lands.

**Exactly one migration, additive only:** no new table, no column added, no CHECK weakened; `000006`'s bytes are **not edited** — the widening lands as DROP CONSTRAINT + re-ADD in a new migration.

**Token rules (binding, from the 2026-11-14 rulings + ADR-011a):**

- **`waiting_for_payment` carries NO grace timer** — the grace cycle anchors at `past_due` entry (dunning exhaustion, T+0) and nowhere else; the machine carries exactly two timers (this ticket builds neither — 368c).
- `waiting_for_payment` edges ONLY to `wizard_in_progress` (phase 2; exit (a): captured first payment ≥ 0) or `past_due` (exit (b): dunning exhaustion only — never the first failed attempt). **Never directly to `active`/`suspended`/`deleted`/`abandoned`.** Exit (a) re-pointed at the two-phase fold — the direct `→active` edge pinned at the waiting_for_payment fold is **superseded**; record this at the consuming lane.
- `provisioning → pending_accept` is the **only** source edge into `pending_accept`; `pending` exists at mint (one definition, never two; no timer pinned; minted out-of-band (sales-led) or at wizard-open — same row); `pending_accept → waiting_for_payment` on the accept fact only, straight — **no `invite_accepted` state exists or may be minted; `complete` never minted — alias for `active`.**
- Phase-2 `wizard_in_progress` is the same token as phase 1 — role/audience discriminates (the `role` field `b2.org_admin` / the ephemeral first-admin binding), never a new value; no `admin_wizard_in_progress`.
- Slug reservation forever for past_due/suspended/deleted/purge; never returns to pool; `abandoned` reap untouched.
- Reactivation regimes (D5) are **not built here** — this ticket widens the machine only; the `past_due → active`, `suspended → active` (preconditions strengthened, ADR-011a D3/D5), `deleted → restore` edges are added to the map with their guards, but the reactivation invocations ride 368c/368f lanes and TKT-316h's confirm seam.

**Audit classes (D9):** one mask-only row per transition and per refusal — `(tenant_id, class, effect, verdict)`; no freeform metadata; no slug/email/name/PAN/amounts/invoice/subscription ids; journey-pre-tenant rows ride `deps.PlatformAudit`; platform leg via `PlatformAuditLogger.Log` (`apps/core/internal/audit/platform_logger.go`); tenant leg via tenant-scoped `AuditLogger` once the tenant schema exists. Action strings name themselves at the emit sites (ADR-012a D8 pattern).

## Scope

- In scope:
  - `StatusPending`, `StatusPendingAccept`, `StatusWaitForPayment`, `StatusPastDue` constants — **exact Go spellings are fixed at dispatch, never invented prematurely**; the four persisted tokens are byte-equal to the four strings above.
  - `AllowedTransitions` extended to carry, with fail-closed guards named per edge, exactly the ADR-011a D3/D11 edge set:
    - `pending → wizard_in_progress` (at first save / step-1 wizard dispatch only; one definition; any other source refused) — D11
    - `wizard_in_progress → provisioning` (HEAD, reused; Half-1 B1 wizard completion)
    - `provisioning → pending_accept` (the **only** source edge into `pending_accept`; wizard-completed journey) — D11
    - `pending_accept → waiting_for_payment` (invite-accept fact only; no `invite_accepted`) — D11
    - `waiting_for_payment → wizard_in_progress` (phase 2; exit (a); role/audience discriminates) — D11
    - `wizard_in_progress → active` (phase 2; completion carrier named at dispatch, never invented) — D11
    - `waiting_for_payment → past_due` (exit (b); dunning exhaustion only; T+0 = exhaustion instant) — D11/D1
    - `active → past_due` (D2: confirm-seam failure surface only; undecidable ⇒ refuse + alert + audit) — D2
    - `past_due → active` (D5: payment confirmed at the attach/swap confirm seam; self-serve) — D5
    - `past_due → suspended` (D1: T+30 sweep only — fired by 368c, guarded here) — D1
    - `suspended → active` (HEAD edge reused; **preconditions strengthened** — payment confirmation PLUS idempotent re-provision; slug/tenant-id never change; no re-invite; no fresh wizard) — D5
    - `suspended → deleted` (HEAD edge reused verbatim — ADR-011 `:256`; `deleted_at` semantics per ADR-011 §4) — D1
    - `deleted → (restore)` (operator-assisted only; three conjuncts each fail-closed; the edge exists in the map as the named restore leg; invocation lands with the restore lane, D-2) — D5
    - **No other edges exist.** Empty rows: no `past_due → deleted`, no `past_due → abandoned`, no `active → deleted` reuse by this lifecycle, no `suspended → past_due`, no edge out of purge, no direct `waiting_for_payment → active|suspended|deleted|abandoned`. Anything else is `invalid_transition` at the guard, never a guess.
  - **Single Go-first migration**, one commit with the model: model/Bun registration measured at dispatch (journey/tenant model registration if any — measured, never assumed) → `PublicModels()`/`TenantModels()` as applicable → additive `ALTER TABLE public.tenants DROP CONSTRAINT tenants_status_journey_chk` + re-ADD with the widened 11-value list → `.{up,down}.sql` pair generated/reviewed per the Go-first chain (`docs/architecture/migration-policy.md`) — **model + SQL in the same commit; never hand-written SQL for dev** (the `migrate diff` exception class is forbidden here).
  - `000006_tenant_journey_checks.up.sql` re-cited (never edited); `000006`'s seven-value CHECK is replaced only by the new migration's DROP+re-ADD.
  - **Audit wiring at the transition seams** per D9 — one mask-only row per transition and per refusal (emit-site action strings per ADR-012a D8).
  - Parity/ticket-template row handling per the migration-policy chain; `schema-erd.md`/`table-schemas.md` refreshed in the same commit if the chain requires (measured at dispatch).
- Out of scope / non-goals:
  - **No Stripe artefact change of any kind**; no webhook, no subscription read, no confirm-seam invocation — those ride TKT-316h and 368c/368d.
  - **No phase-2 completion carrier invention** — named at the consuming build/dispatch, never here.
  - **No reactivation invocation** — the edges exist as guarded transitions; the invocations ride their lanes (D5 regimes); this ticket wires no payment path.
  - **No state until dispatch** — constants and map widening land only under dispatch.
  - **No `apps/web`/`apps/admin`/`apps/ops`**; nothing rendered.
  - **No `invite_accepted`, no `admin_wizard_in_progress`, no minted `complete`** — ever; `complete` stays an alias for `active`.
  - **No payment-gate changes** — the untracked `apps/core/internal/journey/payment*.go` bypass is untouched.
  - No timer logic (368c); no notice dispatch (368d); no reaper (368e); no purge (368f); no worker (368a).

<!-- SCOPE BOUNDARY RULE satisfied: consumed — the frozen machine (owner: ADR-011/TKT-049; widened additively, parent bytes preserved), migration-policy Go-first chain (owner: docs/architecture/migration-policy.md). Produced — the widened machine + CHECK consumed read-only by 368c/d/e/f. -->

## Implementation details

- **Constants (pinned):** exact Go spellings fixed at dispatch (proposal-order only: `StatusPending`, `StatusPendingAccept`, `StatusWaitForPayment`, `StatusPastDue`) — **the persisted strings are byte-equal** `pending`, `pending_accept`, `waiting_for_payment`, `past_due`. Any deviation is a defect, caught by the CHECK itself.
- **Map (pinned):** extension additive; HEAD edges preserved verbatim (`wizard_in_progress → provisioning|abandoned`, `provisioning → active|provisioning_failed`, `provisioning_failed → provisioning`, `active → suspended|deleted`, `suspended → active|deleted`); new edges as listed in Scope; the `suspended → active` row carries the strengthened-precondition comment naming D5 (comment, not redefinition).
- **Guard semantics (pinned):** every new edge fires only from its named source with its named precondition class; **undecidable/unreadable ⇒ refuse + alert + audit** (D2/D11 discipline); refusals emit one D9 row; never a guess, never fail-open.
- **Migration (pinned):** additive DROP + re-ADD; the re-added list = seven HEAD values + `pending`, `pending_accept`, `waiting_for_payment`, `past_due` (11 values); `IF EXISTS` discipline per HEAD's idiom; `down.sql` restores the seven-value CHECK (never drops `tenants`); **number assigned at land time — never pinned here; never below the TKT-316h reservation (`000048`); re-measure `000048`'s status at dispatch**; same commit as the model (Go-first); `PublicModels()` diff and the migration in one commit.
- **Audit wiring (pinned):** at each transition seam (the handler/guard layer that takes the edge), one `PlatformAuditLogger.Log` (or tenant-scoped `AuditLogger` where a tenant schema exists) row with `(tenant_id, transition-class-or-refusal-class, verdict)`; no freeform metadata; action strings mint at the emit site; purge/restore classes (`purge_signoff`/`purge_executed`/`restore_accepted`/`restore_refused`) belong to 368f — not wired here.
- **CHECK discipline (pinned):** the DROP+re-ADD names constraint `tenants_status_journey_chk` explicitly; the re-ADD asserts the 11-value list; a parity test (scratch venue or `000005/000006` class fixture) asserts the CHECK vocabulary.
- **Phase-2 discrimination (pinned):** no new token; the phase discriminant is the `role` field (`b2.org_admin` / ephemeral first-admin binding) read at the enrollment lane — never re-encoded in the machine, never a column added here.

## Plan

1. Dispatch intake: re-measure HEAD anchors (constants, map, CHECK, migration head, TKT-316h reservation, SDK) — dated decision-log rows.
2. Constants + map extension + guard comments; build green; `go vet`.
3. Bun model registration (if any — measured) + the Go-first pair; scratch-venue proof of the DROP+re-ADD (fresh scratch only; **never the durable cluster**; pgtest-15432 class only if a venue is used, recorded in the close evidence).
4. Audit wiring at the seams; refusal-path fixtures (undecidable ⇒ refuse + row).
5. Fixtures: every new edge allowed/refused/undecidable; the superseded `waiting_for_payment → active` edge asserted absent; `complete` asserted never minted.
6. QA gate (owner: backend-testing + QA + backend-lead + database-lead co-review): suite + coverage ≥60% new logic; `go vet ./...`; staticcheck SA1019; backend-lead A-floor review; doc-integrity FINAL.
7. Lead close-out (owner: database-lead or backend-lead per dispatch): ACs ticked with evidence; SHAs in `## Audit`; `Status` flip in the close commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-16 | **Cut as TKT-368b under the TKT-368 family; draft only; no dispatch; no migration number pinned** | The user's 2026-11-16 instruction authorises the cut; ADR-011a D4/D11 pin the land-time number discipline; pinning `000052` at cut would race TKT-316h's `000048` reservation and bypass land-time assignment. The four persisted tokens are byte-equal as ruled. | Pinning a number (rejected: D4 is binding; land-time only); editing `000006` in place (rejected: the additive DROP+re-ADD discipline is binding; the parent's bytes — `000006` — stay frozen); adding new columns/tables (rejected: D4 forbids; one carrier only); inventing Go constant names at cut (rejected: exact spellings fix at dispatch; persisted bytes are pinned, identifiers are not). |
| 2026-11-16 | **The superseded direct `waiting_for_payment → active` edge is recorded as superseded; exit (a) re-points to phase-2 `wizard_in_progress`; `pending_accept → waiting_for_payment` is straight with no `invite_accepted`** | The 2026-11-14 two-phase fold superseded exit (a)'s target and forbade the confirmation state; this ticket's map must record the supersession so no future lane re-adds the direct edge by habit. | Keeping both exits (rejected: two truths); minting `invite_accepted` "for the confirm UX" (rejected: ruled out verbatim; accept fact is a fact consumed on the enrollment lane, never a state). |
| 2026-11-16 | **`waiting_for_payment` carries NO grace timer and edges only to `wizard_in_progress` (phase 2) or `past_due`; `active → past_due` fires only on the confirm-seam failure surface; undecidable ⇒ refuse + alert + audit everywhere** | The in-flight correction (binding, 2026-11-14) and D2's corroboration law: webhooks corroborate, never flip; the machine carries exactly two timers; this ticket widens vocabulary and guards, never clocks. | Webhook-driven entry (rejected: D2 verbatim); a `waiting_for_payment` grace clock (rejected by the correction verbatim); fail-open guards "to keep the wizard moving" (rejected: every D2/D11 failure mode fails closed). |
| 2026-11-16 | **Slug stays reserved forever for past_due/suspended/deleted/purge; the `abandoned` reap is untouched; no slug release rides this ticket** | ADR-011a D3's slug-lock pin and D10's scope fence; `abandoned` remains the only slug-releasing class. | Returning slugs at `deleted` (rejected: the lock is forever through purge; release is an operator act outside this ADR); folding slug release into the CHECK widening (rejected: unrelated scope). |

## Acceptance criteria

- [ ] **AC1 — The four constants exist; persisted bytes byte-equal.** Pass bar: `grep -nE '"(pending|pending_accept|waiting_for_payment|past_due)"' apps/core/internal/journey/contracts_draft.go` at dispatch HEAD ⇒ four hits, exactly; a scratch fixture asserts the CHECK accepts each and rejects `invite_accepted`/`admin_wizard_in_progress`/`complete`.
- [ ] **AC2 — HEAD edges preserved; new edges exactly the D3/D11 set.** Pass bar: a fixture table asserts the full map byte-for-byte (HEAD edges + the 13 new edges this ticket adds) — any extra edge fails the test; `git diff <dispatch-base>..HEAD -- contracts_draft.go` reviewed against ADR-011a D3/D11 row-by-row in `## Verification`.
- [ ] **AC3 — The superseded `waiting_for_payment → active` edge is absent.** Pass bar: `grep -n 'StatusWaitForPayment' contracts_draft.go` contains no `{… StatusActive …}` entry; fixture asserts `invalid_transition` for the direct edge.
- [ ] **AC4 — CHECK widened additively, same commit as the model.** Pass bar: `git show --stat <land-commit>` lists the `.up.sql`/`.down.sql` pair AND the model/registration in one commit; `.up.sql` contains `DROP CONSTRAINT tenants_status_journey_chk` + re-ADD with 11 values; `000006_tenant_journey_checks.up.sql` in the diff ⇒ zero hits.
- [ ] **AC5 — No new table, no column added.** Pass bar: the migration contains no `CREATE TABLE` and no `ALTER TABLE … ADD COLUMN`; `"""` scan of the pair for those tokens exits 1.
- [ ] **AC6 — Land-time number respected.** Pass bar: the landed pair's numeric prefix is recorded in `## Verification` with the `ls apps/core/migrations | tail` read from the land moment; `000048` status quoted (TKT-316h reservation intact or explicitly re-measured); no number asserted at cut.
- [ ] **AC7 — One audit row per transition/refusal, mask-only.** Pass bar: fixtures per new edge (pass + each refusal class) assert exactly one row matching `(tenant_id, class, effect|refusal-class, verdict)`; `grep -inE 'pan|amount|invoice|subscription_id|slug|email' <new audit emit sites>` ⇒ zero hits; `metadata` free-form absent.
- [ ] **AC8 — Undecidable ⇒ refuse + alert + audit.** Pass bar: fixtures inject unreadable reads at two new edges ⇒ no transition taken, refusal row present, alert seam invoked; state remains the prior value.
- [ ] **AC9 — `complete` never minted; `invite_accepted`/`admin_wizard_in_progress` never appear.** Pass bar: `git grep -in -E 'invite_accepted|admin_wizard_in_progress'` at dispatch HEAD ⇒ zero hits; `grep -n '"complete"' contracts_draft.go` ⇒ zero hits.
- [ ] **AC10 — Gates exit 0** (doc-integrity; uniqueness; scope-clarity `--staged`; `go vet`; staticcheck SA1019; coverage ≥60% new logic; database-lead co-review filed in `## Audit`). Pasted.
- [ ] **AC11 — No out-of-scope surface moved.** Pass bar: `git diff --name-only <base>..HEAD` lists only `apps/core/internal/journey/`, `apps/core/internal/models/`, `apps/core/migrations/`, this ticket, the README if the closer flips the row, and `schema-erd.md`/`table-schemas.md` if the chain required them; zero `apps/web|apps/admin|apps/ops|payment*.go`.
- [ ] **AC12 — `suspended → active` carries the strengthened preconditions as a recorded comment, not a new edge.** Pass bar: the map comment names D5 verbatim (payment confirmation PLUS idempotent re-provision; slug/id never change; no re-invite; no fresh wizard); reviewer confirms no behaviour beyond the edge itself exists in this ticket.

## AC waivers

None — draft ticket; no AC is ticked.

## Verify at dispatch (all `verify`-tagged)

1. HEAD re-measure: constants file, map, CHECK clause (`000006:82-99`), migration head, `000048` reservation status, TKT-316h dispatch status (D-5/D-3).
2. Exact Go constant spellings — fixed at dispatch with reasoning, never invented at cut.
3. Whether the journey/tenant Bun model registers in `PublicModels()`/`TenantModels()` and what the parity harness requires — measured, never assumed.
4. The land-time number (assigned by the ending lane via `ls apps/core/migrations`, recorded in `## Verification` — never pinned).
5. Which transition seam carries the audit emit per edge (handler vs guard) — design pass at dispatch.
6. Whether `schema-erd.md`/`table-schemas.md` move in the same commit (migration-policy chain) — measured at dispatch.
7. Phase-2 completion carrier — named at this consuming build or deferred with trigger (never invented).
8. Whether any scratch venue is required for the DROP+re-ADD proof; if used, pgtest-15432 class only, recorded.

## Verification

Owed at close; nothing has been run yet (draft). Commands owed in gate order: package suite with coverage ≥60%; `go vet ./...`; `go tool staticcheck -checks SA1019 ./internal/journey/... ./internal/models/...`; doc-integrity; uniqueness; scope-clarity `--staged`; database-lead co-review. Evidence pastes here and in `## Audit`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: package suite + coverage | owed at dispatch |
| (pending) | (pending) | Static gate: `go vet ./...` + staticcheck SA1019 | owed at dispatch |
| (pending) | (pending) | **Code review (QA stage) — grade pending** | owed; `A` floor; team lead only (never the implementer); database-lead co-review of the migration |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed; exit 0 |
| (pending) | (pending) | Close verdict + commits | owed; `Status` flips only in the close commit |

## Files touched (TKT-368b)

| File | Change | Commit |
| ---- | ------ | ------ |
| `apps/core/internal/journey/contracts_draft.go` | constants + map widening + comments | pending |
| `apps/core/migrations/<land-time>_<slug>.{up,down}.sql` | additive DROP+re-ADD | pending |
| `apps/core/internal/models/…` (if registration measured) | model + `PublicModels()` | pending (conditional) |
| `docs/architecture/schema-erd.md` / `table-schemas.md` (if chain requires) | same-commit refresh | pending (conditional) |
| `apps/core/internal/journey/*_test.go` | edge/guard/audit fixtures | pending |
| this file + `docs/tickets/README.md` + session log | lifecycle rows per gate | as landed |

## Risks / open questions

- **R1 — TKT-316h lands first and consumes `000048`.** The land-time rule absorbs any order; the CHECK widening takes the next free number at land moment; never renumbered.
- **R2 — The map is widened but no lane fires the edges.** Honest state: the machine is contract-only until 368c/368d dispatch; nothing at HEAD (or after 368b alone) serves a `past_due` tenant — recorded, never implied otherwise.
- **R3 — Guard semantics drift from D2/D11 under implementation pressure.** Every guard lands fail-closed with an audit row; the reviewer checks direction-of-failure per edge; a fail-open guard is a defect class.
- **R4 — `complete` sneaks in as "just an alias constant".** AC9 greps zero; the alias is documentation in the ADR, never a token in the machine.
- **R5 — Audit rows leak PII.** Mask-only tuple asserted in fixtures; emit sites carry no slug/email/amount by construction; reviewer scans for them.

## Honesty constraints (restated from the cut — binding on this ticket)

- ADR-011a accepted ≠ build authorised; `draft` until its pre-flight ACCEPT plus the user's dispatch ruling.
- No migration number at cut; `000048` reserved by TKT-316h; land-time only.
- `000006` is never edited; additive DROP+re-ADD only, same commit as the model.
- No AC ticked at cut; no state minted at cut; `complete` stays an alias, never a token; `invite_accepted`/`admin_wizard_in_progress` never exist.
- The payment-gate bypass (`apps/core/internal/journey/payment*.go`) is untouched; no Stripe path is wired by this ticket.
- Every `verify`-tagged row is unproven until its owner/trigger discharges it.

## Refs

- [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) · [ADR-004b](../adr/ADR-004b-tenant-admin-journey-perimeter.md) · [ADR-027](../adr/ADR-027-two-origins.md) · `docs/architecture/migration-policy.md` · [TKT-049](TKT-049-tenant-journey-impl.md) · [TKT-316h](TKT-316h-saas-connect-subscriptions.md) · [TKT-368](TKT-368-tenant-grace-lifecycle-temporal-family.md) · `apps/core/internal/journey/contracts_draft.go:70-76` · `apps/core/migrations/000006_tenant_journey_checks.up.sql:82-99` · `apps/core/migrations/000019_platform_audit_log.up.sql:26` · `apps/core/internal/audit/platform_logger.go` · `docs/sessions/2026-11-16.md` · `docs/tickets/README.md`
