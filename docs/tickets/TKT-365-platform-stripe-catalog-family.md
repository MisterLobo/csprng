<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-365 — Platform Stripe catalogue family (ADR-012d) (parent)

- **Type:** docs
- **Priority:** P3
- **Tags:** backend, security, database
- **Status:** draft
- **Responsible agent:** project-manager (the dispatch pointer moves per child at dispatch)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-15); (pending) implementers per child; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-15
- **Linked sessions:** `docs/sessions/2026-11-15.md`
- **Linked ADR:** [ADR-012d — Platform Stripe catalogue and its provisioning](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) (**accepted** 2026-11-15 at `a609c7a56` — user in-session ruling "accept ADR-012d"; overall B+, floor B−) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) (accepted) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) (accepted) · [ADR-047](../adr/ADR-047-stripe-port-family.md) (accepted) · [ADR-004a](../adr/ADR-004a-rbac-full-role-matrix.md) (accepted) · [ADR-012d's parents](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) as listed there.

> **Priority justification (P3).** The family is enabling work on an accepted decision — ADR-012d was accepted 2026-11-15; nothing is broken (the platform SaaS catalogue is simply not built, which is honest); the registry/provisioner/gate lanes are the prerequisites of the money gate (TKT-316g) going live. It is not P0/P1/P2 (no defect, no exposure), and it must not be read as optional.

## Goal

One parent governs the **platform Stripe catalogue implementation family** pinned by the accepted [ADR-012d](../adr/ADR-012d-platform-stripe-catalog-provisioning.md): the paying-only vocabulary re-freeze, the `public.plans` value-free registry substrate, the deploy-time one-shot Stripe provisioner plus read-only reconciler, the boot-time read-only fail-closed readiness gate plus its manifest carrier, and the human price-change path. The family is cut as **drafts only**; this parent carries the shared context, the dependency DAG, the sub-ticket map, and the explicit NOT-cut list. Every child stays `draft` until the user dispatches it individually; nothing in this parent authorises a build, an unfreeze, or a dispatch.

**Standing cut ruling (2026-11-15):** the user, in-session, after accepting ADR-012d — "accept ADR-012d" (ADR accepted at `a609c7a56`, `docs(adr-012d): accept on the user's ruling`) — directed that the catalogue-family implementation tickets be cut **as drafts only**, dispatch being each ticket's own explicit user ruling. Recorded in `docs/sessions/2026-11-15.md` (`2026-11-15T15:27:28+08:00`, owner Supervisor). This regroup (2026-11-15, later in-session) folds those drafts into one numbered family per the TKT-316 pattern.

## Background / context

**Why the family exists.** ADR-012d accepted ≠ build authorised. The ADR pins the platform ordinary-account SaaS catalogue surface — registry substrate, exact artefact set, one-shot deploy-time provisioner, boot read-only gate, read-only reconciler, human change path, custody pins — and names its own Deferred build rows (D-1, D-13, D-14, D-6, D-2/D-3, D-5) plus the next-touch fold items. An implementer following the ADR cuts tickets against named seams, not against vibes; the family is that cut, packaged once so no lane re-derives the framing.

**What ADR-012d binds (read the ADR in full — it is the contract; this is the index of its load-bearing pins):**

- **`public.plans` is a value-free, platform-global registry** — `plan_key` TEXT UNIQUE NOT NULL; lifecycle cells (`status`/`retired_at`-class); `price_present` presence signal only — **never amount/currency/cadence/tier/Price-id cells, ever**; RLS N/A by construction; never tenant-scoped; no `tenant_id`; never `tenant_template`; seed is idempotent `INSERT … ON CONFLICT (plan_key) DO NOTHING` with `price_present=false` literal; rows created only by the deploy/migration-time Go-first chain; never a runtime mint; never a `tenants.plan` backfill.
- **Go-first migration chain** — Bun model → `PublicModels()` → hand-reviewed `.{up,down}.sql` pair (no `migrate diff` at HEAD) → same commit as model → `schema-erd.md` same commit; `000050`-class next number measured at dispatch; no renumbering.
- **Deploy-time one-shot provisioner only** — before any app instance serves the catalogue; once per deploy, never per replica, never at boot, never a request-path port; lookup-before-create, sequential, idempotent, verify-after-create (kind/`livemode`/`active`/binding/interval(+`_count`)/currency/`unit_amount`/`metadata.plan_key`/stable handle), **canonical-projection digest** (`stripe-catalog-digest-vN`-class) — never raw Stripe JSON; re-runs converge; duplicates/mismatch ⇒ fail deploy; `price_present` flips `true` only after live verification persisted by the provisioner.
- **Boot-time read-only fail-closed gate** — readiness-class probe at the existing `handleReadinessWithCheckers` + `DefaultCheckers` seam (`apps/core/internal/server/handlers.go`, `health.go`); reads a migration-provisioned manifest (or equivalent); **zero Stripe network I/O at boot**; zero per-replica writes; all-or-nothing zero-state refusal; `/readyz` never gates checkout by itself.
- **Read-only reconciler** — cadence read vs manifest; verdict-only writes; TTL'd verdict; `unverifiable ⇒ unsellable`; never auto-repairs; existing subscriptions unaffected; repair only by explicit operator/ruling act + provisioner rerun.
- **Human change path (D6)** — propose → server-side policy validation → digest-bound signed approval artifact (maker-checker + sudo/step-up, ADR-004a discipline) → apply = one-shot provisioner rerun against the approved digest → verify. New Price for future sales only; retired Prices refuse new confirms, resolve for existing subs; no unilateral platform-admin change of public list pricing; break-glass is explicit/time-boxed/audited/post-hoc-reviewed.
- **Platform ordinary SaaS lane only** — platform ordinary Stripe account; `AccountRef=platform-saas`; prod always OpenBao Transit (`secret/data/stripe/platform/api-key`); dev-only env names; no tenant-MoR custody; no `Stripe-Account` header; platform custody of tenant-MoR material never conferred.
- **Fail-closed everywhere; `price_present` never backed by a static seed truth**; entitlement-catalog carriers and `PlanCatalogLock` belong to **ADR-012a D-6** — **out of scope for this family**; the product vocabulary re-freeze is product's (ADR-012a D-7) — it is this family's TKT-365a, product owns the numbers.

**The user's 2026-11-15 in-session questionnaire rulings (verbatim intent, recorded in the session file):** (i) catalogue tickets cut as drafts after acceptance — dispatch is per-ticket; (ii) the founder-path billing surface the user named is `/onboarding/billing` — inside the **frozen** `apps/web` onboarding lane; naming the surface is not an unfreeze ruling; nothing is dispatched against `apps/web/src/app/onboarding/*`; (iii) the display-price source ruling is **static product copy + CI sync guard** — never `public.plans`.

**Why not one ticket.** Five lanes, five close bars, four disciplines (product ruling / Go-first chain / deploy path / authz ceremony). One ticket = one lane, one close bar; lettered children under one parent preserve shared framing without merging close bars or QA gates.

## Scope

- In scope (this parent):
  - Family framing, the DAG, the child map, family-wide ACs, this tracking table, and the index rows (PM owns `docs/tickets/README.md`).
  - The explicit NOT-cut list (below) — recorded so a future lane does not cut the excluded ticket by reflex.
- Out of scope / non-goals (this parent):
  - Any build, any code, any migration, any dispatch, any AC tick in any child.
  - Any change to ADR-012d (byte-frozen at `a609c7a56`; only the pre-registered next-touch fold items may move, and they land in TKT-365b, never here).
  - `apps/web` — frozen; the onboarding lane is untouched by every member of this family.
  - The billing/founder-path display ticket — **deliberately not cut; blocked on the user's surface/unfreeze ruling** (see NOT-cut).

<!-- SCOPE BOUNDARY RULE satisfied: this parent consumes ADR-012d (accepted; the contract) and produces only the family map + index rows; the boundary between parent and children is one lane/one close bar each. -->

## The dependency DAG

```
TKT-365a  paying-only vocabulary re-freeze (product R-number ruling-gated; ops+core seam vocabulary)
   │       gates: the Pro/Scale confirm path at the ops edge — NOT the registry build itself
   ▼
TKT-365b  plan-registry build (ADR-012d D-1; ADR-012a D-6 registry substrate; next-touch folds)
   │       gates: every row TKT-365c/365d/365e bind to; unblocks the `public.plans` confirm path
   ▼
TKT-365c  deploy-time provisioner (D-13; verify-after-create; digest; `price_present` flip; reconciler folded)
   │       requires the manifest carrier at deploy time → 365d's carrier lands first or in parallel;
   │       built against a `ManifestStore` seam — the concrete carrier is 365d's
TKT-365d  boot-time read-only gate + manifest carrier (D-4 / D-14; readiness probe; all-or-nothing zero-state refusal)
   │       365c and 365d are otherwise parallel; both require 365b
   ▼
TKT-365e  human price-change path (D6) — propose→validate→approve(apply=provisioner rerun)→verify(reconciler); last: requires 365b+365c+365d
```

Order constrains **start**, never **close**. No child may start before (a) its predecessors named above and (b) the user's dispatch ruling for that child. TKT-365a is ruling-gated (product), not build-gated — it may start the moment product rules, before 365b.

## Sub-ticket map (one line each)

| Child | One-line goal | Status | Landing SHAs |
| ----- | ------------- | ------ | ------------ |
| [TKT-365a](TKT-365a-paying-only-vocabulary-refreeze.md) | Paying-only vocabulary re-freeze at the ops/core seam vocabulary, `000006` header, `table-schemas.md` plan cell (ADR-012a D-7) — product owns the numbers; gates the Pro/Scale confirm path | draft | (pending) |
| [TKT-365b](TKT-365b-plan-registry-public-plans.md) | `public.plans` value-free substrate: Bun model, `PublicModels()`, hand-reviewed migration pair + idempotent seed exactly four rows (`price_present=false`), ERD same commit, value-free CI grep; folds ADR-012d's next-touch items (i–iv) — (i) citations fixed (`:38`/`:140`/`:272`), (ii) D4 static-pin struck, (iii) closed by R-number ruling `bb1527544` + ADR-012e USD block, (iv) closed by option (i) user ruling + ADR-047a sibling-in-cut; never five rows | done | `5bc0d1a5` (model+pair+gate+ERD) · `3d72fda0` (ADR-012d fold) · close commit (this family row flip is one line) |
| [TKT-365c](TKT-365c-deploy-time-stripe-provisioner.md) | One-shot deploy-time provisioner (lookup-before-create, sequential, idempotent, verify-after-create, canonical-projection digest, `price_present` flip only post-verification) + read-only reconciler (verdict-only, TTL'd, never auto-repair); never at boot, never per-replica | done | `4b4eeeba8` (engine) · `c3a63a32a` (entry) · `cb686dd31` (argv fix) · close commit (this family row flip is one line) |
| [TKT-365d](TKT-365d-boot-readonly-catalog-gate.md) | Boot-time read-only fail-closed readiness gate at the `handleReadinessWithCheckers`/`DefaultCheckers` seam (all-or-nothing zero-state refusal; class-only refusals; zero network, zero writes) + the migration-provisioned digest-manifest carrier (sentinel/unverified; `UNIQUE(plan_key)` + TTL index; never `tenant_template`) | done | `3c8375dbd` (carrier) · `d78ef2250` (checker+fixtures+runbook) · `4c973d512` (AC8 ruling) · `538d63a8a` (pin, E1 fix) · `ef9073ecb` (venue suite, E1 fix) · close commit (this family row flip is one line) |
| [TKT-365e](TKT-365e-human-price-change-path.md) | Human price-change path (D6): sudo/step-up + maker-checker, digest-bound signed approval artifact, server-side policy validation, new Price for future sales only, apply = provisioner rerun, verify = reconciler; `platform_audit_log` mask-only | draft | (pending) |
| [TKT-365f](TKT-365f-deploy-time-provisioner-wiring.md) | Deploy-time catalogue provisioning wiring (ADR-012d/ADR-047a; binding the durable spawn lanes — read-only `PlansReader` + one-way `PresenceWriter` on `public.plans` and the carrier-backed `ManifestStore` adopted by reference from `000051_plan_manifest` — at `cmd/provision-catalog` process start; zero DDL, zero re-migration, zero new env names) | done | `4b46597a` (dispatch decision rows) · `f94eec16` (code: bindings + composition) · `2f0c97cc` (runbook) · `2af96ec8` (build evidence) · `78e308dfd` (session record) · close commit (this family row flip is one line; the close commit cannot cite its own SHA — it is recorded in the session log) |
| [TKT-365g](TKT-365g-provisioner-registry-seed-subcommand.md) | Deploy-time registry backstop seed subcommand — `provision-catalog seed`: additive idempotent ON CONFLICT DO NOTHING insert of exactly the four paying-only keys, value-free, all postures, explicit operator/deploy-invoked (child of TKT-365) | done | `23d61b74` (code+tests+Status flip; README mirror in-commit) · `b2f02dbe` (runbook) · `6cffe507` (evidence; ACs 1–6, 8, 10 ticked) · `e34bc789` · `27090619` (sessions) · close (this flip) — full record at `docs/sessions/2026-11-16.md`; gates: testing PASS · security ACCEPT · backend-lead ACCEPT grade A (money-adjacent) |

## Explicitly NOT cut (recorded so it is never cut by reflex)

1. **The founder-path billing-display ticket — NOT CUT.** The user named the surface as `/onboarding/billing`, which lives inside the frozen `apps/web` onboarding lane (`GATE-ONBOARDING-FROZEN`). An unfreeze requires the user's explicit ruling and a ticket whose `Authorizer` row is exactly `user` plus an `Onboarding-Unfreeze: user-authorized <YYYY-MM-DD> <TKT-NNN>` waiver; none of that exists. The display-source ruling (static product copy + CI sync guard — never `public.plans`) is recorded, but **the surface is unresolved**, and this family will not pre-cut a ticket against a frozen path or against a migrated home whose price-list shape has not been ruled. Owner: the user (surface ruling) + product (copy). Trigger: the user's ruling.
2. **Entitlement-catalog carriers and `PlanCatalogLock`** — ADR-012a D-6's build (entitlement_catalog tables, keyset lock, enforcement) — its own family when dispatched; **out of scope here** by ADR-012d D8's fence and the user's brief.
3. **Enterprise per-contract Price artefacts** — negotiated-only, per contract, its own ticket/audit/approval (ADR-012d D2/D6/D-4/D-15); **no public Enterprise artefact ever**.
4. **Add-ons / SKUs / storage overage / SLA attestation** — ADR-012d D8; the 2026-11-14 product non-candidates stand.
5. **Disputes/dunning flows; external `plan_change` API; add-on rulings; D-7 enum cap mechanics** — separate lanes, separate rulings.
6. **Any ADR-012d text change beyond the pre-registered next-touch fold items** — exactly four, all landing in TKT-365b: (i) the citation fix (`:196`/`:198` → `:236`/`:237`, ADR-012a Deferred D-6/D-7 rows); (ii) the D4 "migration-supplied static pin" clause strike; (iii) the not-decided row owed for the Pro/Scale `unit_amount`/currency source (owner product+backend-dev); (iv) the not-decided row owed for the ADR-047 family binding vs deploy-time operator tool (owner backend-lead). Nothing else may move; anything else lands via the amendment/review loop, never a silent edit.
7. **Any `tenants.plan` backfill** — ADR-012a D-11; product/backend's gate; never in this family.

## Implementation details

- This parent commits to **nothing** beyond the DAG, the child map, the gates, and the NOT-cut list. The children carry the technical pins; a pin that lives in a child is never restated here as binding.
- **Shared family invariants (every child restates its own applicable subset in its own Scope/Honesty sections):** platform ordinary SaaS lane only; `AccountRef=platform-saas`; prod always Transit at `secret/data/stripe/platform/api-key`; dev-only env names; never a prod dev-flag; fail-closed everywhere; value-free registry; mask-only audit; `tenant_template` untouched; `apps/web` untouched; no `Stripe-Account` header; no tenant-MoR custody; no price cells anywhere.
- **Interfaces between children:** TKT-365b produces the `public.plans` substrate (rows + model + seam) consumed read-only by TKT-365c/365d/365e and by the confirm lane; TKT-365d produces the manifest carrier (migration-provisioned, sentinel-unverified) consumed write-side by TKT-365c and read-side by the boot gate and (via verdict freshness) by TKT-365e's verify step; TKT-365c produces the provisioner/reconciler invoked by deploy (never by the app) and by TKT-365e's apply step. Each child states the boundary of what it consumes/produces; nothing is built "because the parent said so".
- **Index shape (PM-owned):** the README block carries this parent row plus the five child rows, same commit as (or immediately after) the ticket cuts; statuses unchanged; `draft` throughout until a user dispatch ruling.

## Plan

1. Cut child drafts TKT-365a–365e (done in the same sitting; each commit carries `Refs:` naming its ticket).
2. Mirror the family in `docs/tickets/README.md` — one block, parent row + child rows, TKT-316-style ordering.
3. Session section appended (`docs/sessions/2026-11-15.md`), stamped with the exact local clock.
4. On any user dispatch ruling: pre-flight runs **first** (both read-only halves, every AC bar executed, fix→re-review, hard cap 10 passes) per the standing draft-ticket pre-flight; the child flips `draft → open` only on ACCEPT at the same HEAD.
5. QA gate (per child, when dispatched): scoped suites with coverage; `go vet ./...`; static analysis; **team lead code review — seven criteria, `A` floor — with grade + per-criterion findings in the child's `## Audit`**; doc-integrity gate (FINAL, read-only) exit 0.
6. Lead close-out (owner: the child's team lead): ACs ticked with evidence, commits listed with SHAs, `Status` flip in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-15 | **Cut as one numbered family TKT-365 with lettered children TKT-365a–365e, per the user's in-session regroup ruling (2026-11-15), replacing the standalone-number cut (365 paying-only kept as child 365a); parent patterned on TKT-316** | The user ruled in-session that the catalogue implementation tickets group as ONE numbered family like TKT-316 — one parent carrying shared context, lettered children sharing the number. Lettering preserves parent-level deduplication of framing (DAG, standing acceptance ruling, NOT-cut list) without merging lanes or close bars; the TKT-316 precedent shows the index shape this corpus already reads well. | Five standalone numeric tickets (rejected by the user's ruling — forks framing and buries the DAG); one mega-ticket (rejected: five lanes/five close bars; unreviewable); no family parent, index-only row (rejected: the DAG and NOT-cut list need a binding home, not prose in a session log). |
| 2026-11-15 | **ADR-012d acceptance (2026-11-15, `a609c7a56`) is recorded as the standing cut ruling — and explicitly does NOT dispatch any child** | The user's acceptance row says it verbatim: acceptance opens no lane; each child's dispatch is its own explicit user ruling; draft→open flips only on pre-flight ACCEPT plus the user's ruling at that HEAD. | Treating acceptance as family-wide dispatch (rejected: acceptance grants nothing; each flip is a separate act); cutting children as `open` (rejected: pre-flight owed; the user dispatches). |
| 2026-11-15 | **DAG pinned: 365a → (365b) → {365c, 365d} → 365e; 365a gates the confirm path only; order constrains start, never close; 365a is ruling-gated, not build-gated** | Registry rows are the substrate 365c/365d/365e bind to; the provisioner needs the manifest carrier at deploy time (365d lands it; 365c builds against the carrier interface in parallel); the change path spans all three predecessors (apply = provisioner, verify = reconciler/verdict, retire = registry lifecycle cell); 365a is a product ruling first, a build second — it must not be queued behind a build it does not depend on. | Parallel start for all five (rejected: 365e and the Pro/Scale confirm path would race their substrates); linear 365a→365b→365c→365d→365e (rejected: 365c and 365d share only 365b as a gate and are parallel lanes); 365a folded into 365b (rejected: product's lane, different owner, different gate). |
| 2026-11-15 | **The billing founder-path display ticket is deliberately NOT cut; the surface (`/onboarding/billing`, frozen `apps/web`) and its unfreeze are the user's to rule; the display-source ruling (static product copy + CI sync guard) stands recorded but inert without the surface ruling** | The user's in-session questionnaire set: the surface named is inside the frozen onboarding lane; naming is not an unfreeze; the freeze lifts only via the user's waiver discipline (`Authorizer: user` + `Onboarding-Unfreeze: user-authorized <date> <TKT-NNN>`). Cutting a draft against a surface the fence forbids would be pre-empting a ruling the user explicitly returned to themselves. | Cutting the display ticket under this family now (rejected: pre-empts the user's surface ruling; touches the fence); cutting it against `apps/admin`'s `/tenant-onboard/billing` instead (rejected: not ruled either — the user returned the question, not a rehoming); recording nothing (rejected: NOT-cut is information; the next lane must not re-ask by reflex). |
| 2026-11-15 | **`price_present` truth lives only with the provisioner; the registry seed ships it `false`; no child may back it from a static source — restated family-wide** | ADR-012d D2/D3 binding pin; ADR-012 rejects row-presence-as-proof; database-lead's advisory (manifest ships sentinel/unverified) is carried here and in the children. | Seed `price_present=true` "because we know we will provision" (rejected: a stored claim, not proof — the exact class ADR-012d rejects); letting the reconciler or migration flip it (rejected: D3/D5 forbid). |
| 2026-11-15 | **No `tenant_template` row, ever; no Stripe network in any migration; no price/amount/cadence/currency cell in `public.plans` — family-wide** | ADR-012d D1 + migration-policy Go-first chain; the tenant-template chain is DDL-only at HEAD; value-free is the registry's binding property. | A `display_label` amount cell "for convenience" (rejected: second price truth); seed via migration calling Stripe (rejected: unreplayable, unreviewable — D1/D3). |

## Acceptance criteria

- [ ] **AC1 — Family exists with the standing acceptance ruling recorded** (`a609c7a56`, user 2026-11-15). Pass bar: this file and the session log both name it; `git log --oneline -1 -- docs/adr/ADR-012d-platform-stripe-catalog-provisioning.md` shows `a609c7a56` or a descendant.
- [ ] **AC2 — All five children exist, carry the family framing and the honesty constraints, and stay `Status: draft`.** Pass bar: `ls docs/tickets/TKT-365[abcde]-*.md` ⇒ five files; each carries `- **Status:** draft`, the structure comment, a linked-parent reference, and a restated honesty-constraints section (`grep -c 'Honesty constraints' docs/tickets/TKT-365[abcde]-*.md` ⇒ ≥1 per file).
- [ ] **AC3 — The DAG is recorded in this file and echoed per child.** Pass bar: each child's Background names its predecessors and the both-must-precede rule; `grep -l 'dependency DAG' docs/tickets/TKT-365[abcde]-*.md` ⇒ five files.
- [ ] **AC4 — The NOT-cut list is recorded** (billing display; entitlement carriers/PlanCatalogLock; Enterprise per-contract Prices; add-ons; disputes/dunning; backfill). Pass bar: §NOT-cut enumerates all six with owners and triggers; `grep -c 'NOT cut' this-file` ≥ 1.
- [ ] **AC5 — Index block landed.** `docs/tickets/README.md` carries the parent row plus the five child rows in one block (status `draft` throughout; PM-owned). Pass bar: `grep -n 'TKT-365' docs/tickets/README.md` shows six rows; `node scripts/gate-ticket-uniqueness.mjs` ⇒ exit 0.
- [ ] **AC6 — No dispatch implied.** No child flips `open`, no AC ticks, no build lands from this family cut. Pass bar: `git log --oneline --grep='Refs: TKT-365'` over this cut shows only `docs(tickets)`/`docs(sessions)` commits; `grep -l '\- \[x\]' docs/tickets/TKT-365*.md` ⇒ zero hits.
- [ ] **AC7 — Gates exit 0 at every commit of this cut.** `node scripts/gate-doc-integrity.mjs` ⇒ 0; `node scripts/gate-ticket-uniqueness.mjs` ⇒ 0; `node scripts/gate-ticket-scope-clarity.mjs --staged` ⇒ 0; session gates (order/future/filename/same-date) ⇒ 0. Pasted in `## Verification`.
- [ ] **AC8 — Nothing under the frozen lanes moved.** `git diff --stat` over `apps/web/`, `apps/admin/`, `apps/ops/` for this cut ⇒ only files this family's children plan to touch at their own dispatch, and at cut time none. Pass bar (at cut): the cut's diff touches only `docs/tickets/TKT-365*.md`, `docs/tickets/README.md`, `docs/sessions/2026-11-15.md`.
- [ ] **AC9 — The children carry the not-decided rows owed to the ruling, never invented answers** (digest version token; stable lookup handle; manifest carrier type + `UNIQUE(plan_key)`/TTL index shape; once-per-deploy mechanism class; reconciler cadence/TTL; Pro/Scale currency source; ADR-047 family binding vs deploy-time operator tool). Pass bar: each named not-decided row appears in at least one child or in this file with owner + trigger, and none is asserted as decided.
- [ ] **AC10 — The parent closes last.** Parent `done` verdict may not land before every child is `done` or recorded `closed` with a reason; the sub-ticket map carries the closing SHAs. Pass bar: this box may be ticked only by the closer with all five children's rows filled.

## AC waivers

None — draft family; no AC is ticked.

## Verify at dispatch (all `verify`-tagged)

1. Every child's HEAD anchors re-measured at its own dispatch (this file was cut against `20d85a65c`; ADR-012d at `a609c7a56`).
2. Whether any child needs splitting further (one lane/one close bar) at its own pre-flight — pre-flight measures, never assumes.
3. The exact `000050`-class migration head at TKT-365b dispatch.
4. Product's R-number ruling for TKT-365a — the entire child is gated on it.
5. The seven not-decided rows owed to the user/ruling lanes — each is re-read at the dispatching ruling, never carried forward silently.
6. The index block position after any future family fold.

## Verification

Owed at close; nothing has been run yet (draft — no implementation exists). Commands owed, in gate order, for this parent's own close: doc-integrity gate, uniqueness gate, scope-clarity gate (staged). Child tickets carry their own suites.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: children green | owed; parent closes last |
| (pending) | (pending) | Static gate: not applicable to this docs parent beyond the gates | owed |
| (pending) | (pending) | **Code review (QA stage) — not applicable (docs parent); child tickets carry their own A-floor reviews** | owed per child |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed; exit 0 |
| (pending) | (pending) | Close verdict + commits | owed; `Status` flips only with all children closed |

## Files touched (TKT-365)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-365-platform-stripe-catalog-family.md` | family cut | cut commit |
| `docs/tickets/TKT-365a-paying-only-vocabulary-refreeze.md` | child cut (renumbered from standalone draft) | cut commit |
| `docs/tickets/TKT-365b-plan-registry-public-plans.md` | child cut | cut commit |
| `docs/tickets/TKT-365c-deploy-time-stripe-provisioner.md` | child cut | cut commit |
| `docs/tickets/TKT-365d-boot-readonly-catalog-gate.md` | child cut | cut commit |
| `docs/tickets/TKT-365e-human-price-change-path.md` | child cut | cut commit |
| `docs/tickets/README.md` | family block | `docs(tickets):` commit |
| `docs/sessions/2026-11-15.md` | session section | session commit |

## Risks / open questions

- **R1 — The user dispatches out of DAG order.** The children name their gates; if the user rules a different order at a dispatch ruling, that ruling is the gate — recorded, never argued in place.
- **R2 — Pre-flight rejects a child at pass ≤10.** Per the standing rule the child is folded or, at pass 10, closed permanently with reasoning; the parent's map is updated by the closer in the same pass.
- **R3 — The billing-display surface ruling arrives while this family is in flight.** It does **not** widen any child's scope; it spawns its own ticket under its own waiver discipline.
- **R4 — ADR-012d fold demand vs byte-frozen text.** The only lawful ADR text movement inside this family is TKT-365b's pre-registered next-touch fold; anything else lands via the amendment/review loop, never a silent edit.
- **R5 — Shared-tree interleave.** `docs/tickets/README.md` and this file are hot paths; explicit pathspec staging only; interleaves escalate to the Supervisor, never resolve by revert.

## Honesty constraints (restated from the cut — binding on this family)

- ADR-012d accepted (`a609c7a56`) ≠ build authorised. Every child stays `draft` until the user dispatches it individually.
- No AC is ticked anywhere in this family at cut; the parent's own ACs tick only at family close.
- No dispatch is implied by numbering, ordering, lettering, or the index rows.
- Every `verify`-tagged placeholder is unproven until its owner/trigger discharges it.
- Stripe artefacts are never minted from a ticket cut; the provisioner runs only at deploy, only under a user dispatch.
- No billing-display ticket exists; none may be cut before the user rules the surface.

## Refs

- [ADR-012d](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) · [ADR-047](../adr/ADR-047-stripe-port-family.md) · [ADR-004a](../adr/ADR-004a-rbac-full-role-matrix.md) · [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) (family pattern precedent) · `docs/sessions/2026-11-15.md` · `docs/tickets/README.md`
