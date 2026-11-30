<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-365a — Paying-only vocabulary re-freeze — ops `KnownPlans`, core `ValidatePlan`, `000006` header, `table-schemas.md:55-72` stale plan cell (ADR-012a D-7)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, docs, database
- **Status:** draft
- **Responsible agent:** product (owns the ruling; `Responsible agent` = the next-action pointer — the user dispatches)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-15); (pending) product (ruling, if dispatched); (pending) backend-dev (implementation); (pending) backend-testing (testing); (pending) QA (static gate); (pending) backend-lead (code review, A floor); (pending) backend-lead (closer)
- **Created:** 2026-11-15
- **Parent:** [TKT-365 — platform Stripe catalogue family](TKT-365-platform-stripe-catalog-family.md) — shared family framing, dependency DAG, and the NOT-cut billing-display ruling live there
- **Linked sessions:** `docs/sessions/2026-11-15.md`
- **Linked ADR:** [ADR-012a — plan registry and subscription mechanics](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) (accepted) — D-7 (the vocabulary re-freeze row, Deferred; measured at `:237`; ADR-012d mis-cites it as `:196` — see TKT-365b's fold). [ADR-012d — platform Stripe catalogue and its provisioning](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) (accepted, 2026-11-15) — D-2/D-3 Deferred rows and the vocabulary half of its Context C15. [ADR-012 — premium feature gating](../adr/ADR-012-premium-feature-gating.md) (accepted) — paying-only pin 8 (`:52`). [TKT-316h](TKT-316h-saas-connect-subscriptions.md) — P4 pricing record and the stale-`KnownPlans` measurements.
- **Depends on:** product's R-number ruling for the exact paying-only key set (ADR-012a D-7 trigger; ADR-012d Deferred D-2/D-3 trigger) — **no dispatch, no build, no AC tick until that ruling exists**. Blocks the Pro/Scale confirm path at the ops edge and the registry-backed `patchTenant(slug, { plan })` path; does **not** block the TKT-365b registry build itself.

> **Priority justification (P3).** Enabling work on an accepted decision — ADR-012a (accepted 2026-11-13) and ADR-012d (accepted 2026-11-15) both name this re-freeze as a Deferred gate; at HEAD `Scale` is refused at the ops edge (`KnownPlans` = `Free|Pro|Enterprise`, `ValidatePatchTenant` 422s anything outside it), so the platform SaaS catalog cannot admit `Scale` at runtime. Nothing is broken in the data-integrity or money sense, hence not P1/P2; it gates other work, hence not P4+.

> **Owner note (recorded, never silently reconciled).** ADR-012a D-7 and ADR-012d D-2 both name the re-freeze owner as **product + backend-lead**. The 2026-11-15 in-session user brief that commissioned this cut names **product + backend-dev**. This ticket is cut per the user's brief (the brief is the user's act and governs the cut), with the drift recorded here and in the cut report; if the user wants the ADR-named pairing back, that is a one-line index/field edit at dispatch, never an inference made by an agent.

## Goal

The platform SaaS plan vocabulary is re-frozen to the product-ruled **paying-only** set everywhere it is expressed at HEAD: ops `TenantJourneyContract.KnownPlans` (`apps/ops/TenantJourney/TenantJourneyDtos.cs:46-51`, 422 at `:349-354`), core `ValidatePlan` (`apps/core/internal/journey/model.go:147-157`), the `000006_tenant_journey_checks.up.sql` "product-OPEN" header comment (`:31-33`), and the stale `public.tenants.plan` cell in `docs/architecture/table-schemas.md` (`:55-72`, measured `:64`). After this ticket, `Scale` is admissible at the ops edge, `Free` is absent everywhere a plan value is expressed, and the registry build (TKT-365b) admits against a frozen enum rather than an open one.

**Not the goal:** the registry build (TKT-365b), the confirm seam, the provisioner, any price, any artifact, any `tenants.plan` backfill.

## Background / context

**Why now.** ADR-012d was accepted 2026-11-15; its D2 pins "One Product per paying-only plan key — the keys are the closed enum's values" against "product's, per ADR-012a D2/D-2/D-7; at draft HEAD the corpus-recorded baseline is `pro`, `scale`, `enterprise`-class keys". The baseline is corpus-recorded but the seam vocabulary at HEAD is stale: ops still admits `Free` and refuses `Scale`; core validates shape only; the docs still show `starter|growth|enterprise`. TKT-316h's close recorded this as the named blocker behind AC5's inability to flip a plan at the venue. The paying-only ruling is user-ruled (2026-11-12; ADR-012 Context pin 8; reaffirmed ADR-012a D9); the corpus price record is TKT-316h P4 (Pro $99/mo list · Scale $399/mo list · Enterprise negotiated, floor-constrained, **no public Enterprise list, no public Price artefact**) and the 2026-11-13 cadence ruling (TKT-316h decision log `:204`; Pro/Scale monthly-only; Enterprise annual-default; plan keys never carry cadence — interval is Stripe Price metadata).

**HEAD measurements (2026-11-15, re-verify at dispatch — the tree drifts):**

- `apps/ops/TenantJourney/TenantJourneyDtos.cs:46-51` — `KnownPlans = ["Free", "Pro", "Enterprise"]`; the `/// <summary>Step-3 plan labels (TKT-044 mockup …)</summary>` comment above it is mockup-era; the 422 at `:349-354` renders `plan must be one of: …` from the set.
- `apps/core/internal/journey/model.go:147-157` — `ValidatePlan` is shape-only (non-empty, ≤64 chars) with an explicit comment pinning the vocabulary as "product-OPEN (see TKT-049 open questions)".
- `apps/core/migrations/000006_tenant_journey_checks.up.sql:31-33` — "Plan vocabulary: intentionally NO plan CHECK here… the labels) are still product-OPEN (see TKT-049 open questions)". This is a **comment**; committed migration DDL is never edited to change data, and this ticket may touch at most the comment, and only per the dispatch ruling (see verify-at-dispatch #4).
- `docs/architecture/table-schemas.md:64` — `plan | TEXT | starter | growth | enterprise` (stale cell; the live vocabulary is Pro/Scale/Enterprise, paying-only).
- `TKT-049` open questions — the historical source of the "product-OPEN" pin; the re-freeze is the act of closing that openness at the seam vocabulary level.
- `apps/admin/src/app/tenant-onboard/billing/page.tsx` — at HEAD the selector already renders paying-only cells (`PLAN_OPTIONS = ['Pro','Scale','Enterprise']`, `apps/admin/src/lib/tenant-journey/validation.ts:32`); this ticket **verifies, never widens** that surface.

**Enterprise.** Enterprise is contact-us / negotiated-only: **no public price, ever**; it is never a public self-serve artifact (ADR-012d D2/D8; TKT-316h P4). The re-frozen vocabulary *admits* the enterprise key at the seam; it never carries a price for it.

**The `Free` retirement.** Per the paying-only ruling lineage (2026-11-12 pin-8; the recorded 2026-11-13/14 rulings), `Free` does not exist in the platform SaaS catalog. Deleting it from the seam vocabulary is the whole point; `Free` rows in *historical* records (logs, audit) are never rewritten.

## Scope

- In scope:
  - ops: re-freeze `KnownPlans` to product's ruling; update the 422 message and the mockup-era comment; widen/narrow the step-3 validation cell only to the frozen set.
  - core: implement product's ruling for `ValidatePlan` — either (i) closed-enum refusal of keys outside the frozen set, or (ii) shape-only retained with the vocabulary enforced at the registry/confirm seam instead — **which of the two is product's ruling; this ticket does not choose** (see Verify-at-dispatch #3).
  - `docs/architecture/table-schemas.md`: refresh the `public.tenants.plan` cell to the frozen paying-only vocabulary + a pointer to `public.plans` as the authority (doc change, same commit as the seam change it describes).
  - `000006_tenant_journey_checks.up.sql` header comment: correct the "product-OPEN" comment **only if the dispatch ruling authorises touching a committed migration file for a comment-only change**; otherwise the correction lands in the next migration's header (see Verify-at-dispatch #4). No DDL byte changes; no checksum-impacting edits.
  - `TKT-049` open-questions row + `docs/architecture/table-schemas.md` cross-references: mark the re-freeze at the seam vocabulary level (doc edits only).
  - Machine-checkable proof that `Scale` passes ops validation post-freeze and `Free` does not.
- Out of scope / non-goals:
  - The TKT-365b registry build (`public.plans` model, migration, seed) — never this ticket.
  - Any Stripe artifact, price, provisioner, manifest, or reconciler work (TKT-365c).
  - The confirm seam, attach/swap logic, `TenantPlanConfirmed*` audit rows (TKT-316h/TKT-316g lanes).
  - **No backfill of `tenants.plan`** — never, in any form (stale values stay stale; the registry + lifecycle cells adjudicate at the seam). ADR-012a D-11 owns that gate.
  - **No CHECK constraint** on `public.tenants.plan` — adding one is a schema change with existing-row implications; it is not this ticket's call. If product wants it, it is a separate database ticket with its own review.
  - **No `tenant_template` rows, ever.**
  - **No price, currency, amount, or cadence cell anywhere**; Enterprise carries no public price; no add-ons; no `$0`/trial vocabulary.
  - **No unfreeze of `apps/web` onboarding, no edit to any frozen lane.**
  - **No edit to `000048`/`000049` or any applied migration's DDL.**
  - **No edit to ADR-012/012a/012d text** (their folds belong to TKT-365b's next-touch row).
  - **No `apps/admin` or `apps/web` surface change** (the billing page is already paying-only at HEAD; verify-only).

<!-- SCOPE BOUNDARY RULE satisfied: the interface this ticket CONSUMES is the product ruling (ADR-012a D-7); the boundary sits exactly at the ruling — this ticket implements whatever product rules, and rules nothing itself. The registry confirm seam (TKT-365b's lane) is named out of scope, not silently included. -->

## Implementation details

- **The ruling is the contract.** The frozen key set, the casing (`pro` vs `Pro`), and the enforcement posture (closed-enum refusal at both seams vs shape-only + registry-enforced) are product's to rule and are recorded as a decision-log row at dispatch. At HEAD the ops set is title-case (`Free|Pro|Enterprise`) and the corpus-recorded baseline keys are lower-case-class (`pro`, `scale`, `enterprise` — ADR-012d D2); the mapping is part of the ruling, never guessed.
- **ops seam (`TenantJourneyDtos.cs`):** `KnownPlans` becomes the frozen paying-only list; the 422 message renders from it unchanged; the step-3 plan validation (`:349-354`) needs no structural change beyond the set. `ValidatePatchTenant`'s other bounds are untouched.
- **core seam (`model.go`):** under ruling (i), `ValidatePlan` gains the closed-enum check (exact match against the frozen set; error class unchanged in shape — `errValidationf`); under ruling (ii), `ValidatePlan` stays shape-only and the vocabulary enforcement rides the TKT-365b registry read at the confirm seam — in which case this ticket records that explicitly and does not add a check. The registry read itself is **not** built here (TKT-365b boundary).
- **`table-schemas.md` cell:** the `plan` row becomes `pro | scale | enterprise`-class plus a note naming `public.plans` as the row authority and this ticket's dispatch ruling as the source of exact casing. Existing text is replaced in the same commit as the ops/core change it documents — never a standalone doc edit.
- **Migration header:** comment-only; no DDL; if the dispatch rules the committed file untouchable, the correction lands in the next migration's header instead and this ticket records that outcome.
- **Interfaces consumed / produced:** consumed — product's ruling (input, recorded verbatim in the decision log); ops `PATCH` contract (its 422 behaviour is asserted by the existing contract suite); produced — a frozen seam vocabulary both lanes can assert mechanically.
- **Nothing else moves.** No proto, no wire, no DTO projection beyond the 422 text, no audit class mint.

## Plan

1. Dispatch ruling intake: record product's R-number ruling verbatim (key set, casing, enforcement posture (i)/(ii), `000006` handling, `table-schemas.md` target text) as a dated decision-log row. If product has not ruled, STOP — no build.
2. Implement ops change + contract-suite update (if the suite asserts the stale set, update the assertion to the frozen set — assertion drift is the point).
3. Implement core change per ruling (i) or record ruling (ii) as a no-op with the seam note; update `model_test.go`-class coverage for both accept and refuse paths.
4. Same commit: `table-schemas.md` cell refresh (+ `TKT-049` marker if applicable).
5. Same commit or immediately following: `000006` comment correction per ruling (or the next-migration-header outcome).
6. Verify-only pass over `apps/admin` billing surfaces: `PLAN_OPTIONS` assertion unchanged; record the measurement, change nothing.
7. Run the full gate set: ops contract suite (`dotnet test`), core suite (`go test ./internal/journey/ -count=1`), `go vet ./...`, doc-integrity, uniqueness, scope-clarity.
8. QA gate (owner: testing + QA agents + team lead): scoped suites with coverage; static analysis; **team lead performs the code review** — seven criteria, `A` floor, grade + per-criterion findings in `## Audit`.
9. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-15 | **Cut as a draft per the 2026-11-15 in-session user ruling — drafts only, no dispatch, no AC tick, no enforcement; the catalogue-family drafts are cut as [TKT-365a–TKT-365e](TKT-365-platform-stripe-catalog-family.md) under parent TKT-365 (2026-11-15 regroup ruling — lettered children, one family number, TKT-316-style)** | The user's in-session ruling after accepting ADR-012d ("accept ADR-012d", 2026-11-15; ADR accepted at `a609c7a56`) directed the PM to cut the catalogue-family implementation tickets as drafts. ADR-012d acceptance opens no lane; dispatch is each ticket's own explicit user ruling. This ticket exists so the re-freeze — an ADR-012a D-7 / ADR-012d D-2 owed item — is dispatchable as a scoped unit rather than absorbed silently into the registry build. | Folding the re-freeze into TKT-365b (rejected: the re-freeze is product's ruling lane, the registry build is backend/database's; folding them would couple a product ruling to a build gate and blur the D-2/D-7 owner discipline); cutting it as open/dispatched (rejected: acceptance authorises nothing; only the user flips draft→open); skipping it (rejected: ADR-012a/012d both name it; skipping silently strands `Scale` at the ops edge). |
| 2026-11-15 | **Owner cut as product + backend-dev per the user's brief; ADR-012a D-7 / ADR-012d D-2 both name product + backend-lead — drift recorded, escalated, never silently reconciled** | The commissioning brief is the user's act and names the pairing; the ADRs are the corpus pin. The truthful move is to execute the brief and surface the drift (report to the Supervisor), not to edit either source. At dispatch the user (or product) may correct the field; that is a one-line act. | Silently adopting the ADR pairing (rejected: overrides the user's explicit brief); silently adopting the brief and deleting the ADR rows (rejected: ADR text is byte-frozen absent a fold/amendment); leaving the owner blank (rejected: an ownerless draft is undispatchable). |
| 2026-11-15 | **No backfill of `tenants.plan`, no CHECK constraint, no `tenant_template` row, no price cells — ever, in this ticket** | Stale plan values in existing rows are adjudicated at the seam by lifecycle/registry rules, not by rewriting history; a CHECK over live data needs its own migration review and its own blast-radius analysis; `tenant_template` is the tenant-template chain and the platform catalogue is platform-singleton by ADR-012a/012d D1; price truth lives on Stripe Prices only (ADR-012a D5; ADR-012d D1/D2). | Backfilling `starter→pro`-class mappings (rejected: mapping is product's ruling, rewrites history, violates ADR-012a D-11); adding a CHECK with the frozen set (rejected: not this lane's call; existing rows would fail the constraint); adding currency/amount cells "for display" (rejected: ADR-012d D1 value-free pin — never). |
| 2026-11-15 | **Enterprise admits at the seam, carries no public price; `Free` is deleted from seam vocabulary, never from history** | Paying-only is absolute at the vocabulary layer (ADR-012 Context pin 8); Enterprise is negotiated-only with no public list/Price artefact (TKT-316h P4 record; ADR-012d D2/D8); deletion applies to what the seam offers, never to what logs/audits already recorded. | Keeping `Free` as a hidden alias (rejected: a back door is a door); an Enterprise public price (rejected: contradicts P4 and ADR-012d D2 — never). |
| 2026-11-15 | **The ruling is a precondition, not a build input to improvise** — no dispatch, no ops/core edit, no doc edit until product rules key set + casing + posture** | ADR-012a D-7's trigger is explicitly "product's R-number ruling"; inventing the frozen strings is exactly the invented-contract-decision failure the ticket-quality rules forbid. At HEAD two spellings coexist in the corpus (`Free|Pro` title-case in ops; `pro|scale|enterprise` baseline in ADR-012d D2); the ruling reconciles them. | Cutting with guessed keys (rejected: invents product's contract); blocking the ticket on anything other than the ruling (rejected: over-gating). |
| 2026-11-15 | **Renumbering trace: this file was cut as standalone `TKT-365-paying-only-vocabulary-refreeze.md` and renumbered to `TKT-365a` in the same uncommitted cut when the user regrouped the catalogue family into one numbered parent (TKT-365, lettered children TKT-365a–365e, TKT-316-style) later on 2026-11-15** | The user's in-session regroup ruling requires the one-parent family shape; the standalone draft had not been committed at the regroup moment, so the lettered-child convention applies retroactively to this cut via an explicit pathspec move; references to the standalone number in this file and in the session record refer to this file. No content changed beyond the renumbering, the parent link, and this row. | Committing then renumbering (rejected: false attribution windows; one logical cut = one commit family); keeping the standalone number and cutting a separate parent (rejected: two numbering schemes for one family); rewriting the cut decision row above to name the family from the start (rejected: append-only; the cut decision stands as recorded, superseded by this row). |

## Acceptance criteria

- [ ] **AC1 — Ruling recorded.** A dated decision-log row carries product's R-number ruling verbatim (key set, casing, posture (i)/(ii), `000006` disposition, target cell text). Pass bar: the row exists and names the ruling; no ruling ⇒ no build (verify by reading the row).
- [ ] **AC2 — ops frozen set.** `KnownPlans` in `apps/ops/TenantJourney/TenantJourneyDtos.cs` equals the frozen paying-only set and contains no `Free`. Pass bar: `grep -n 'KnownPlans' -A 6 apps/ops/TenantJourney/TenantJourneyDtos.cs` shows exactly the frozen members; `grep -n '"Free"' apps/ops/TenantJourney/TenantJourneyDtos.cs` ⇒ zero hits inside the `KnownPlans` block.
- [ ] **AC3 — ops admission behaviour.** The ops contract suite asserts a PATCH with the frozen `Scale` key is admitted and `Free` is 422 `plan must be one of: …`. Pass bar: `dotnet test` (ops contract suite) exits 0 with the frozen-set assertions green; pasted output in `## Verification`.
- [ ] **AC4 — core posture.** Under ruling (i), `ValidatePlan` refuses keys outside the frozen set and the core journey suite is green (`go test ./internal/journey/ -count=1` exit 0); under ruling (ii), the ticket records that core stays shape-only by ruling and names where vocabulary enforcement lands (the TKT-365b registry read — not this ticket). Pass bar: suite output pasted; the decision-log row names the ruling.
- [ ] **AC5 — `table-schemas.md` cell.** The `public.tenants.plan` row (`docs/architecture/table-schemas.md`) no longer contains `starter`/`growth`/`enterprise`; it names the frozen paying-only vocabulary and `public.plans` as row authority. Pass bar: `grep -n 'starter\|growth' docs/architecture/table-schemas.md` ⇒ zero hits.
- [ ] **AC6 — Migration integrity.** No DDL byte of any applied migration changed; `git diff` over `apps/core/migrations/` shows at most the authorised comment-only delta (or the recorded next-migration-header outcome). Pass bar: `git diff --stat -- apps/core/migrations/` output pasted; `schema_migrations` untouched.
- [ ] **AC7 — No backfill, no tenant_template, no price cells.** `git diff` shows zero writes to `public.tenants` data, zero `tenant_template` paths, zero amount/currency/cadence/price strings added anywhere. Pass bar: `git diff | grep -iE 'amount|currency|price|cadence|trial|\\$0'` outside this ticket's own prose ⇒ zero hits.
- [ ] **AC8 — Billing surface verify-only.** `PLAN_OPTIONS` in `apps/admin/src/lib/tenant-journey/validation.ts` still renders paying-only cells; nothing under `apps/admin` changed. Pass bar: `git diff --stat -- apps/admin` ⇒ empty.
- [ ] **AC9 — Gates green.** `node scripts/gate-doc-integrity.mjs` ⇒ exit 0; `node scripts/gate-ticket-uniqueness.mjs` ⇒ exit 0; `node scripts/gate-ticket-scope-clarity.mjs --staged` ⇒ exit 0; session gates exit 0; `go vet ./...` ⇒ exit 0. Pasted in `## Verification`.
- [ ] **AC10 — Honesty bars held.** Status flipped only by the lead close-out; no AC ticked before QA; no dispatch implied by this ticket's existence; `apps/web` untouched; no frozen lane edited. Pass bar: the lead close-out row in `## Audit` records all four.

## AC waivers

None — draft ticket; no AC is ticked. (A `done` verdict with an unticked box would require the inline token + a row here, per the AC-waiver rule.)

## Verify at dispatch (all `verify`-tagged — never asserted)

1. **HEAD drift** — every line anchor above (`TenantJourneyDtos.cs:46-51`/`:349-354`, `model.go:147-157`, `000006.up.sql:31-33`, `table-schemas.md:64`) is measured at 2026-11-15 and must be re-measured at dispatch.
2. **The exact frozen key set + casing** — product's R-number ruling (title-case vs lower-case; the ops/corpus spellings already diverge in the baselines).
3. **Core enforcement posture** — ruling (i) closed-enum vs ruling (ii) shape-only + registry-enforced.
4. **`000006` header disposition** — comment-only touch authorised, or next-migration-header outcome.
5. **`table-schemas.md` target text** — exact cell copy product/database-lead sign off.
6. **Whether ops `KnownPlans` moves to a shared constant** (ops-only today) — out of scope unless product rules a cross-file constant; do not improvise.
7. **Whether the pending `Scale` 422-message snapshot appears anywhere in `apps/ops` test fixtures** — update fixtures to the frozen set at this dispatch, never after.
8. **`TKT-049` open-questions row text** — product signs the closure wording; this ticket does not close TKT-049 unilaterally.
9. **Gates at the landing commit** — all five named in AC9.
10. **The index row** — PM flips only on status transitions; this ticket stays `draft`.

## Verification

Owed at close; nothing has been run yet (draft — no implementation exists). Commands owed, in gate order: ops contract suite (`dotnet test`), core suite for the touched package, `go vet ./...`, doc-integrity gate, uniqueness gate, scope-clarity gate (staged). Evidence pastes here and in `## Audit`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: scoped suites | owed at dispatch |
| (pending) | (pending) | Static gate: `go vet ./...` + ops build | owed at dispatch |
| (pending) | (pending) | **Code review (QA stage) — grade pending** | owed; `A` floor; team lead only, never the implementer |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed; exit 0 required |
| (pending) | (pending) | Close verdict + commits | owed; PM flips `Status` only in the same commit as the close verdict |

## Files touched (TKT-365)

Planned at cut — SHA column filled as each lands (append-only; never reordered):

| File | Change | Commit |
| ---- | ------ | ------ |
| `apps/ops/TenantJourney/TenantJourneyDtos.cs` | `KnownPlans` frozen to product's paying-only set; comment + 422 | pending |
| `apps/core/internal/journey/model.go` | posture per ruling (i)/(ii) | pending |
| `apps/core/internal/journey/model_test.go` (or equivalent) | accept/refuse coverage | pending |
| `docs/architecture/table-schemas.md` | plan cell refresh | pending |
| `apps/core/migrations/000006_tenant_journey_checks.up.sql` | comment-only, if authorised | pending (conditional) |
| `docs/tickets/TKT-049-*.md` (marker row) | re-freeze marker | pending (if authorised) |
| this file + `docs/tickets/README.md` + `docs/sessions/2026-11-15.md` | family re-cut; index rows; session section | cut commit |

## Risks / open questions

- **R1 — The ruling slips.** This ticket is blocked on product; that is by design, not a defect. Escalation: if the ruling is not forthcoming by the registry build's dispatch, the registry admits its seed keys under TKT-365b's own ruling inputs and this ticket lands independently before any confirm-path integration test runs against `Scale`.
- **R2 — Casing divergence.** ops title-case vs corpus lower-case baseline; if product rules lower-case for ops too, the 422 text and any client fixtures change — widened churn, still one ruling.
- **R3 — Committed-migration comment edit.** If the dispatch refuses the `000006` comment touch, the stale "product-OPEN" comment survives in a frozen file — recorded as a known-stale comment with a pointer row here; never an unauthorised edit.
- **R4 — Interleave.** `apps/ops` and `apps/core/internal/journey` are hot lanes; another lane's uncommitted work may sit in the same files. Stage by explicit pathspec only; an irreconcilable interleave is escalated, never reverted.
- **R5 — Drift discovered, never reconciled silently.** Any conflict between this ticket, ADR-012a, ADR-012d, TKT-316g/316h pins, or the product record is recorded in the decision log and escalated to the user — never resolved in place.

## Honesty constraints (restated from the cut — binding on this ticket)

- ADR-012d accepted ≠ build authorised. This ticket stays `draft` until the user dispatches it.
- No AC is ticked at cut; no AC is ticked by any agent other than the QA/close sequence at dispatch.
- No dispatch is implied by this ticket's existence, numbering, or index row.
- Every `verify`-tagged placeholder is **unproven** until its owner/trigger discharges it — never asserted.
- Stripe artifacts are never minted from a ticket cut; this ticket mints nothing at Stripe at all.
- Enterprise carries no public price; Pro/Scale monthly-only; `Free` does not exist in the platform SaaS catalog; gaps in this list are bugs, not choices.

## Refs

- [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) · [ADR-012d](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) · [TKT-316h](TKT-316h-saas-connect-subscriptions.md) · [TKT-316g](TKT-316g-first-admin-payment-credentialing.md) · [TKT-049](TKT-049-mockup-family-v0.md) · `docs/architecture/table-schemas.md` · `docs/architecture/migration-policy.md` · `docs/tickets/README.md`
