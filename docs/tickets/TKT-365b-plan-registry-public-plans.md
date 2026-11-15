<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-365b — Plan-registry build — `public.plans` value-free substrate (Bun model → `PublicModels()` → hand-reviewed pair → seed) (ADR-012d D-1)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database, security
- **Status:** draft
- **Responsible agent:** backend-dev (implementer); database-lead (review/migration-chain half) — dispatch pointer moves at dispatch
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-15); (pending) backend-dev (implementation); (pending) database-lead (migration-chain review); (pending) backend-testing (testing); (pending) backend-qa (negative tests); (pending) QA (static gate); (pending) backend-lead (code review, A floor); (pending) backend-lead (closer)
- **Created:** 2026-11-15
- **Parent:** [TKT-365 — platform Stripe catalogue family](TKT-365-platform-stripe-catalog-family.md) — family framing, DAG, NOT-cut list live there
- **Linked sessions:** `docs/sessions/2026-11-15.md`
- **Linked ADR:** [ADR-012d — platform Stripe catalogue and its provisioning](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) (**accepted** 2026-11-15, `a609c7a56`) — D1 (registry substrate), D2 (artefact keys bind to it), D7 (admit-or-refuse authority), D10 (audit discipline), Enforcement surfaces (D-1 row), Deferred D-1/D-14, and the review-folded next-touch items. [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) (accepted) — D1/D3/D12/D-6 (registry mechanics, seed provenance, `lock_red`; measured Deferred rows at `:236`–`:237`). [ADR-012](../adr/ADR-012-premium-feature-gating.md) (accepted) — paying-only pin, ownership. [TKT-365a](TKT-365a-paying-only-vocabulary-refreeze.md) — the vocabulary this registry's keys join (ruling-gated).
- **Depends on:** ADR-012d accepted (`a609c7a56`, standing); nothing else hard-blocks the substrate build — the confirm-path integration consumes TKT-365a's frozen vocabulary and the user's dispatch of 365c/365d. **No dispatch until the user rules it.**

> **Priority justification (P3).** Enabling work on an accepted decision — ADR-012d D-1 is the substrate every other child binds to; it gates 365c/365d/365e and the confirm path; nothing is broken and no money moves, hence not P1/P2; it must not be backlogged below P4, hence P3.

## Goal

`public.plans` exists at HEAD as a **value-free, platform-global plan registry**: a `plan_key`-keyed, lifecycle-carrying, presence-only row set created and seeded **only** by the deploy/migration-time Go-first chain, never by a runtime mint, never carrying price truth. After this ticket: the Bun model exists and is registered in `PublicModels()`; a hand-reviewed `NNNN__plan_registry.{up,down}.sql` pair (next free number, measured at dispatch, `000050`-class at HEAD) lands in the same commit as the model; the seed is idempotent (`INSERT … ON CONFLICT (plan_key) DO NOTHING`) with `price_present=false` literal; `schema-erd.md` and `table-schemas.md` are refreshed in the same commit; a fail-closed CI/suite assertion rejects any amount-class cell in plan-carrying tables; and ADR-012d's pre-registered next-touch fold items are landed as this ticket's ADR commit.

## Background / context

**Why now (after acceptance).** ADR-012d's Context C11–C23 measured the unwritten ground this ticket fills: `public.plans` does not exist; `PublicModels()` registers nothing catalogue-shaped (`apps/core/internal/models/public.go:115-154` at ADR draft HEAD — re-verify at dispatch); `migrate` has no `diff` at HEAD (`apps/core/cmd/migrate/main.go`, subcommands `up|down|fresh|status|one|up-to`); no plan migration exists (`000048_saas_subscription_projection`, `000049_payment_method_id` are the freshest pairs); `tenant_template` carries no platform catalogue rows. The database-lead review (B+, ACCEPT) named the advisories this ticket owes: seed `price_present=false`; manifest-side rows ship sentinel/unverified (that carrier is 365d's — recorded here, not built here). The backend-lead review (B+, ACCEPT) named the fold items this ticket carries (below).

**Parent DAG position.** 365a (vocabulary, product-ruling-gated) → **365b (this)** → {365c, 365d} → 365e. This ticket gates every downstream child; it does not itself depend on 365a (the seed keys are product's frozen set — see verify-at-dispatch #2; if 365a lands first the keys agree by construction, if not, this ticket lands against the product-recorded baseline and reconciles at 365a's landing, never silently).

**HEAD facts to re-verify at dispatch (tree drifts):** `public.go` `PublicModels()` list; migration head (`000049` pairs at cut); `schema-erd.md` path and current ERD completeness; the value-free CI-grep home (suite vs script).

## Scope

- In scope:
  - **Bun model** `public.plans` (new or widened into `apps/core/internal/models/`, house pattern): columns exactly `plan_key` (TEXT, UNIQUE NOT NULL) · lifecycle cells (`status` TEXT, constrained values pinned at build — `active`/`retired`-class — and `retired_at` TIMESTAMPTZ NULL) · `price_present` (BOOLEAN NOT NULL DEFAULT false). Nothing else. No `tenant_id`. No RLS (N/A by construction — platform-global).
  - **`PublicModels()` registration** in `apps/core/internal/models/public.go`.
  - **Hand-reviewed migration pair** in the same commit as the model: `NNNN__plan_registry.up.sql` / `.down.sql` (next free number, measured at dispatch; no renumbering). Up = DDL + idempotent seed; down = DROP in FK-safe order. No `migrate diff` anywhere.
  - **Seed** (in the up migration): rows **only** for product-frozen paying-only keys (`pro`, `scale`, `enterprise`-class — exact casing/strings from product's ruling as recorded by TKT-365a, or the corpus baseline if 365a has not landed; see verify-at-dispatch #2); `price_present=false` literal everywhere; `status='active'`; `ON CONFLICT (plan_key) DO NOTHING`. **Enterprise row required** — the registry carries Enterprise; no public Enterprise **Price** exists (the artefact is 365c's ceiling, not this ticket's).
  - **Same-commit doc refreshes:** `docs/architecture/schema-erd.md` (new `public.plans` entity + relationships) and `docs/architecture/table-schemas.md` (new `public.plans` section; value-free column list; `public` placement; note that `public.tenants.plan` stays the pointer and `public.plans` is the row authority).
  - **Value-free CI/suite assertion (fail-closed):** a gate (Go test or script — named at dispatch; `scripts/gate-*` precedent exists) that REJECTs any amount-class column (pattern class: `price|amount|currency|cadence|interval|period|tier|sku|price_id|unit_amount`-class names) in plan-carrying tables (`public.plans` and any successor review pins), and asserts `public.plans` contains no `tenant_id`/`tenant_template` reference.
  - **Negative test(s):** the gate fails on a planted amount-cell fixture (fixture in the test itself; never a committed decoy table).
  - **ADR-012d next-touch fold commit** (docs(adr-012d), its own commit, `Refs: TKT-365b`): (i) citation fix — `:196`/`:198` → `:236`/`:237` (ADR-012a Deferred D-6/D-7 rows); (ii) strike the D4 "migration-supplied static pin" clause (the boot gate reads a provisioner-written manifest — the clause contradicts D3's verify-after-create authority); (iii) add the not-decided row owed for the **Pro/Scale `unit_amount`/currency source** (owner product+backend-dev; trigger: catalogue build dispatch/product's R-number ruling); (iv) add the not-decided row owed for the **ADR-047 family binding vs deploy-time operator tool** (owner backend-lead; trigger: catalogue build dispatch). Append a dated ADR-012d decision-log row recording the fold. **Byte scope: exactly these four items + the log row; nothing else in the ADR moves.**
  - **Migration-policy conformance** (`docs/architecture/migration-policy.md:16-28`): Go-first chain order; RLS policies in Go (none here — N/A); never hand-written SQL *for dev drift* (this pair is the sanctioned hand-reviewed exception because `migrate` has no `diff`).
  - **`tenant_template` assertions:** zero reads/writes/DDL against `tenant_template` in this ticket; suite asserts no plan rows land there.
- Out of scope / non-goals:
  - **No backfill of `tenants.plan`** — never (ADR-012a D-11; product/backend's gate).
  - **No CHECK constraint on `tenants.plan`** — separate database ticket if ever ruled.
  - **No Stripe artefacts, no provisioner, no manifest, no reconciler, no boot gate, no change path** (365c/365d/365e).
  - **No entitlement-catalog carriers, no `PlanCatalogLock`, no keyset enforcement** — ADR-012a D-6's build; its own family; **not this ticket**.
  - **No confirm-seam wiring, no `TenantPlanConfirmed*` registration changes, no webhook changes.**
  - **No price cells, no display labels with price meaning, no cadence cells, no tier names** — value-free is absolute.
  - **No `tenant_template` rows; no per-tenant propagation.**
  - **No change to ADR-012a or ADR-012** (the fold targets ADR-012d only).
  - **No edit to `apps/web`, `apps/admin`, `apps/ops`** (TKT-365a owns the ops seam).
  - **No ADR-012d byte movement beyond the four fold items.**

<!-- SCOPE BOUNDARY RULE satisfied: consumed interfaces — product's ruling (row keys; owner product), migration-policy Go-first chain (owner: corpus pin), TKT-365a's frozen vocabulary (owner product). Produced — the registry substrate; the confirm-lane's read seam; nothing else. The manifest carrier (365d) and the provisioner's write path (365c) are named non-goals, not "also fine to build". -->

## Implementation details

- **Table shape (binding at this ticket):**
  ```sql
  CREATE TABLE public.plans (
      plan_key      TEXT PRIMARY KEY,               -- opaque, closed-enum-bound identity
      status        TEXT NOT NULL DEFAULT 'active', -- lifecycle cell: active|retired-class
      retired_at    TIMESTAMPTZ,                    -- NULL while active
      price_present BOOLEAN NOT NULL DEFAULT false   -- presence signal; never a number
  );
  -- plan_key carries UNIQUE via PRIMARY KEY; an equivalent UNIQUE NOT NULL is lawful if house style demands it.
  ```
  No `id` surrogate key beyond the house default if the house model layer requires one — but **no value-bearing cell may be added**; any addition short of a new user ruling recorded as an ADR amendment is out of contract.
- **Seed (verbatim shape; values fixed by ruling):**
  ```sql
  INSERT INTO public.plans (plan_key, status, price_present)
  VALUES ('pro','active',false), ('scale','active',false), ('enterprise','active',false)
  ON CONFLICT (plan_key) DO NOTHING;
  ```
  Casing per product's ruling (verify-at-dispatch #2). The seed carries **no price_present=true anywhere** — provisioner-only flip (ADR-012d D3).
- **Model:** a Bun model registered in `PublicModels()`; column tags mirroring the DDL exactly (`bun:"plan_key,pk"`-class per house tagging); no relations to tenant models (platform-global); no hooks/mint paths.
- **Lifecycle semantics (pinned):** `retired` rows are **never deleted**; new confirms refuse retired keys (seam rule, lands at the consuming lane — this ticket delivers the cells and the `status` vocabulary, not the refusal wiring); existing subscriptions resolve against retired rows unchanged.
- **Value-free gate shape:** a `go test`-class suite in `internal/models` (or `scripts/`) that introspects `information_schema.columns` for the pinned plan tables and REJECTs on hits; plus a repo grep (`git grep -nE '(price|amount|currency|cadence|interval|period|tier|sku|unit_amount)' -- '*plan*.sql'` empty-or-allowlisted) — exact vehicle named at dispatch, never improvised.
- **The ADR fold commit (its own commit, `docs(adr-012d)`):** executes exactly items (i)–(iv) above; appends one decision-log row to ADR-012d (dated, append-only) recording the four-item fold and citing this ticket; changes no other byte; `gate-adr-review-integrity` must PASS at the fold commit.
- **Interfaces:** consumed — `public.tenants` (read-only posture; untouched), `migration-policy.md`, product's ruling; produced — `plans_bun` read API for the confirm lane (read-only `PlanByKey`-class seam; concrete signature at dispatch), and the value-free gate. The registry **never** answers price questions.
- **Errata honesty:** the ADR cites `PublicModels()` anchors measured at its draft HEAD; if the anchors have drifted (the tree moves), the ticket re-measures at dispatch and records the new anchors in the decision log — never silently keeps stale ones.

## Plan

1. Dispatch ruling intake: record exact seed keys/casing (product ruling via TKT-365a or the corpus baseline), migration head number, and the fold-commit authorisation — as dated decision-log rows. If product's ruling is absent, STOP on the seed casing; build nothing that guesses it.
2. Write the Bun model + registration; `go build ./...`.
3. Hand-write the migration pair; apply via the disposable pgtest venue (`localhost:15432`, role `csprngtest_app`) to prove up/down/idempotence; never the durable 5432; never `cmd/migrate` against a cluster it refuses on.
4. Same commit: seed applied; verify `SELECT plan_key, count(*), bool_and(NOT price_present) FROM public.plans GROUP BY 1` ⇒ one row per key, all false; `.down.sql` proven reversible on a scratch database.
5. Same commit: `schema-erd.md` + `table-schemas.md` refreshes; verify-only pass (no edits) of `apps/web`/`apps/admin`.
6. Value-free gate + negative test land; CI invocation wired per house pattern (named at dispatch).
7. ADR-012d fold commit (items i–iv + decision-log row).
8. QA gate (owner: testing + QA agents + team lead): scoped suites with coverage (`go test ./internal/models/... -coverprofile=coverage.out`; ≥60% on new logic), `go vet ./...`, `go tool staticcheck -checks SA1019 ./...`; **team lead performs the code review** — seven criteria, `A` floor, grade + per-criterion findings in `## Audit`.
9. Lead close-out (owner: team lead): ACs ticked with evidence, commit SHAs in `## Audit`, `Status` flip in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-15 | **Cut as TKT-365b under the TKT-365 family per the user's 2026-11-15 regroup ruling; draft only; no dispatch; no build** | The family cut packages the ADR-012d Deferred D-1 row with its pre-registered fold items; the acceptance ruling opens no lane; pre-flight + a user dispatch ruling gate everything. | Cutting standalone (rejected by the regroup ruling); cutting as open (rejected: acceptance authorises nothing); deferring the fold items to "someday" (rejected: they are owed at the D-1 build dispatch by the acceptance row — now). |
| 2026-11-15 | **Seed ships `price_present=false` for every row; `price_present=true` is provisioner-persisted only (ADR-012d D3) — never by migration, boot, reconciler, or human** | A stored claim is not proof; selling a plan whose live artefact was never verified is the exact silent-failure class this lane exists to close; database-lead's advisory adopted verbatim. | `true` for the known-good keys (rejected: no live verification exists at seed time); a `price_present`-less schema (rejected: ADR-012d D1 pins the presence signal as a column). |
| 2026-11-15 | **Seed rows only for the product-frozen paying-only keys; Enterprise included with no Price** | ADR-012d D2: one Product per paying-only key; Enterprise Product exists (ensured by 365c) but never a public Price; the registry mirrors keys, not artefacts. | Seeding `free`-class keys (rejected: paying-only is absolute); seeding add-on keys (rejected: D8; non-candidates stand); omitting Enterprise (rejected: the registry is the admit-authority for Enterprise confirms too). |
| 2026-11-15 | **Hand-reviewed pair, never `migrate diff`; model+SQL+ERD in one commit; no renumbering** | `migrate` has no `diff` at HEAD (ADR-012d C12); Go-first chain binds (migration-policy `:16-28`); the 000048/000049 precedent shows the discipline holds for additive pairs. | Diff-generated pair (rejected: does not exist at HEAD); split commits (rejected: model/SQL skew); editing an applied migration (rejected: history). |
| 2026-11-15 | **Value-free gate REJECTS on amount-class cells in plan-carrying tables — includes a planted-fixture negative test** | ADR-012d Enforcement-surfaces row pins CI/suite grep as the carrier; a gate that never fails is decoration; the negative test is the only honest proof of teeth. | Doc-only convention (rejected: not fail-closed); allowlist-by-name without introspection (rejected: renames evade it). |
| 2026-11-15 | **The ADR-012d fold lands here (items i–iv only) with its own commit and a decision-log row — never smuggled into a code commit** | The acceptance row pre-registers exactly these four items as owed at the D-1 dispatch; an ADR-text move rides `docs(adr-012d)`, its own logical change, its own gate (`gate-adr-review-integrity`). | Folding inline in the model commit (rejected: one logical change per commit); skipping the fold "to a later ADR edit" (rejected: owed now; drift compounds); touching anything else in the ADR (rejected: byte-frozen beyond the fold). |
| 2026-11-15 | **Two not-decided rows are recorded, NEVER decided, in this ticket and in the fold: Pro/Scale `unit_amount`/currency source (owner product+backend-dev) and ADR-047 family binding vs deploy-time operator tool (owner backend-lead)** | ADR-012d's review record names both as owed rows; ADR-012d is explicit: "No agent may decide these by silence." The fold adds them to the ADR's not-decided list; a later dispatch rules them with product/backend-lead. | Asserting a currency now (rejected: the packet's amount cells did not survive recording intact; amounts are product's lane); binding the provisioner into ADR-047's port family in prose (rejected: ADR-047 carries no Product/Price member; the binding question is exactly what is owed). |

## Acceptance criteria

- [ ] **AC1 — `public.plans` exists with exactly the pinned columns.** Pass bar: `\d public.plans` (pgtest 15432) or `SELECT column_name, data_type, is_nullable FROM information_schema.columns WHERE table_schema='public' AND table_name='plans' ORDER BY ordinal_position` ⇒ `plan_key` / `status` / `retired_at` / `price_present` (± house `id`) — no other value-bearing column; `plan_key` unique; zero `tenant_id`. Pasted in `## Verification`.
- [ ] **AC2 — `PublicModels()` registers the model; `go build ./...` exits 0; Go suite green.** Pass bar: `grep -n 'Plan' apps/core/internal/models/public.go` shows the registration; `go test ./internal/models/... -count=1` exits 0.
- [ ] **AC3 — Seed idempotence.** Pass bar: up-migration applied twice (or `INSERT … ON CONFLICT` replayed) ⇒ `SELECT plan_key, count(*) FROM public.plans GROUP BY plan_key` yields exactly one row per seeded key; `SELECT bool_and(price_present = false) FROM public.plans` ⇒ `t`.
- [ ] **AC4 — No Stripe I/O in the migration.** Pass bar: `grep -inE 'stripe|http|net' apps/core/migrations/NNNN__plan_registry.up.sql apps/core/migrations/NNNN__plan_registry.down.sql` ⇒ zero hits.
- [ ] **AC5 — No `tenant_template`, no `tenants.plan` writes.** Pass bar: `grep -in 'tenant_template' apps/core/migrations/NNNN__plan_registry.*` ⇒ zero hits; migration contains no `UPDATE public.tenants` / `INSERT INTO public.tenants`.
- [ ] **AC6 — `tenants.plan` unchanged in data and DDL.** Pass bar: `git diff` over `apps/core/migrations/` touches only the new pair (+ any authorised comment-only sibling from TKT-365a, which is its own ticket's); `schema_migrations` structure unchanged.
- [ ] **AC7 — Value-free gate fails closed.** Pass bar: the gate suite, run with a planted amount-column fixture, exits non-zero and names the offending cell; with the real schema, exits 0. Pasted.
- [ ] **AC8 — Same-commit refresh.** Pass bar: `git show --stat <model-commit>` lists model + pair + `schema-erd.md` + `table-schemas.md`; `grep -n 'public.plans' docs/architecture/schema-erd.md docs/architecture/table-schemas.md` ⇒ hits in both.
- [ ] **AC9 — ADR-012d fold landed as its own commit.** Pass bar: `git log --oneline --grep='adr-012d' -n 3` shows the fold commit carrying exactly items (i)–(iv) + the decision-log row; `node scripts/gate-adr-review-integrity.mjs` ⇒ exit 0 at that HEAD; ADR diff shows zero other byte changes (`git diff <pre>..<fold> -- docs/adr/ADR-012d-*.md` limited to the fold hunks).
- [ ] **AC10 — Gates exit 0** (doc-integrity, uniqueness, scope-clarity `--staged` at each commit; `go vet ./...`; staticcheck SA1019 clean on touched paths). Pasted.
- [ ] **AC11 — Honesty bars held.** Status stays `draft` until user dispatch + pre-flight ACCEPT; no AC ticked by this cut; `apps/web`/`apps/admin`/`apps/ops` untouched by this ticket; no `tenants.plan` row, amount, or price exists anywhere in the landed diff.

## AC waivers

None — draft ticket; no AC is ticked.

## Verify at dispatch (all `verify`-tagged — never asserted)

1. HEAD drift — every anchor above re-measured; tree is shared.
2. **Exact seed keys + casing** — product's ruling (TKT-365a) or the recorded baseline (`pro`,`scale`,`enterprise`, lower-case as ADR-012d D2 prints them) — recorded, never guessed; if the two disagree the dispatch stops and the conflict is escalated, never reconciled in place.
3. Migration head number (next free; `000050`-class at cut); whether any concurrently-landed pair forces a bump.
4. House Bun tag conventions for the model (spacing/order) — copy `tenants_bun.go` verbatim.
5. Where the value-free gate lives (Go suite vs `scripts/gate-*`) and its CI wiring; name it at dispatch, do not improvise.
6. Whether `.down.sql` requires a sentinel/locking guard for `DROP TABLE` (house precedent in 000048/000049 downs).
7. The `Enterprise` seed key name product uses in the registry (`enterprise` vs another frozen string) — ruling, not choice.
8. Whether `table-schemas.md` records `price_present` as `BOOLEAN` verbatim (it must) — copy from this ticket's pin, never paraphrase into a number-shaped type.
9. ADR-012d fold re-verification at fold HEAD: both `:196`/`:198` citations located and corrected; D4 clause located verbatim before stripping; `gate-adr-review-integrity` green after.
10. Parent index block still accurate at close (PM-owned; not this ticket's to edit mid-flight).

## Verification

Owed at close; nothing has been run yet (draft — no implementation exists). Commands owed, in gate order: Go suite for `internal/models` + the value-free gate suite; `go vet ./...`; staticcheck SA1019; doc-integrity; uniqueness; scope-clarity (staged). Evidence pastes here and in `## Audit`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: scoped suites + coverage | owed at dispatch |
| (pending) | (pending) | Static gate: `go vet ./...` + staticcheck SA1019 | owed at dispatch |
| (pending) | (pending) | **Code review (QA stage) — grade pending** | owed; `A` floor; team lead only |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed; exit 0 |
| (pending) | (pending) | **Migration-venue proof (pgtest 15432 only)** | owed; DDL up/down/idempotence pasted |
| (pending) | (pending) | Close verdict + commits | owed; `Status` flips only in the close commit |

## Files touched (TKT-365b)

| File | Change | Commit |
| ---- | ------ | ------ |
| `apps/core/internal/models/` (model file) + `public.go` | `public.plans` model + `PublicModels()` registration | pending |
| `apps/core/migrations/NNNN__plan_registry.up.sql` / `.down.sql` | hand-reviewed pair + idempotent seed | pending |
| `docs/architecture/schema-erd.md` · `docs/architecture/table-schemas.md` | same-commit refreshes | pending |
| value-free gate (suite or `scripts/`) + fixtures-in-test | fail-closed assertion | pending |
| `docs/adr/ADR-012d-platform-stripe-catalog-provisioning.md` | fold items (i)–(iv) + decision-log row | fold commit |
| `docs/tickets/TKT-365b-plan-registry-public-plans.md` (this file) | lifecycle updates per gate | as landed |

## Risks / open questions

- **R1 — Product's ruling slips.** Seed casing/keys block on it; everything else in this ticket is ruling-independent and may land in parallel commits — but the seed commit does not land without the ruling.
- **R2 — Anchor drift.** ADR-era anchors (`public.go` line ranges, migration head) have likely drifted; re-measure, never cite stale lines as current.
- **R3 — Concurrent lanes touch `public.go`.** Hot file; explicit pathspec; interleaves escalate, never revert.
- **R4 — The fold tempts scope creep.** Any ADR-012d hunk outside items (i)–(iv), or any ADR-012a byte, is out of contract; stop and record.
- **R5 — Someone "helpfully" flips a seed row's `price_present`.** Forbidden; caught by AC3/AC7; treated as a defect, not an optimisation.
- **R6 — pgtest venue unset/down.** The DDL proof venue is the disposable 15432 pod; if unreachable, the AC is recorded as not-run with the venue probe output; never improvised against 5432.

## Honesty constraints (restated from the cut — binding on this ticket)

- ADR-012d accepted ≠ build authorised. This ticket stays `draft` until the user dispatches it.
- No AC is ticked at cut; ticks happen only in the dispatched QA/close sequence.
- No dispatch is implied by this ticket's numbering, lettering, or the parent DAG's order.
- The two not-decided rows owed to the ruling are **never decided here** — they ride the fold, owner-tagged, trigger-tagged.
- Stripe artefacts are never minted from this ticket; the seed never implies a live artefact.
- Value-free is absolute; any amount cell anywhere in this lane is a defect, not a preference.

## Refs

- [ADR-012d](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) · [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) · [ADR-012](../adr/ADR-012-premium-feature-gating.md) · [migration-policy.md](../architecture/migration-policy.md) · [TKT-365](TKT-365-platform-stripe-catalog-family.md) · [TKT-365a](TKT-365a-paying-only-vocabulary-refreeze.md) · `docs/tickets/README.md`
