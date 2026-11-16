<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-041e: The platform-SaaS payment-history registry — public.*, RLS, platform-owned, tenant-readable (lettered sibling of ADR-041)

- **Status:** draft
- **Tags:** architecture, backend, security
- **Date:** 2026-11-16
- **Linked ticket:** none at cut — the consuming build lane (`TKT-316i` or its successor) is cut, if ever, after acceptance by the user's explicit ruling; design-first, ticket-later.
- **Author:** Supervisor (2026-11-16 session) · **Reviewers:** architect (the RLS-completion seam — one `D10`-pattern public-tables carrier expanded across a second lane) · `backend-lead` (registry shape, ingress binding, migration anchors) · `security` (fail-closed half — custody, mask-only discipline, RLS, tenant-readable exposure). No agent sets `Status: accepted`.

<!-- ADR STRUCTURE (user directive 2026-10-02): purpose + audience required; spine Context → Decision → Alternatives → Consequences → References (+ Deferred). Review loop + six-criteria rubric per docs/adr/README.md. -->

## Purpose

The corpus pins a tenant-facing subscription-history ledger as part of the integration-ingress lane (`docs/adr/ADR-041-tenant-admin-journey-transport.md` — D10's `public.*` RLS pattern and the stated note that *"the tenant-payment ledger (subscription history surfaced to the tenant-admin billing page) rides the same public-schema/RLS pattern, pinned to `tenant_id`"*) and pins the retention matrix honestly at *"not present at HEAD"* for the platform leg (`docs/adr/ADR-045-data-privacy-and-retention.md` row 6a). The SaaS subscription lane is landed (`TKT-316h`, ordinary Stripe account, `done`), and the platform-edge ingress lane is cut (`docs/tickets/TKT-316i-stripe-webhooks.md`, `draft`). What binds them — one place to record *"this tenant paid at this date, referenced by this `event_id`"* — has no ADR owner and no table. This sibling settles it now: one registry, pinned once, ownership and readership ruled, before the ingress build freezes its shape and the billing surface guesses at what it can render.

## Audience

- **architect:** owns the public-schema completion — the same `public.*` RLS pattern the network proves, now across a billing-lane sibling; reviews RLS carrier reachability.
- **backend-lead:** owns registry mechanics — insert-only discipline, transaction binding to the ingress dedup insert, migration handling (consumer of Go-first chain at the consuming build, not here).
- **security:** owns the fail-closed half — custody class (platform-owned, VerdictOnly-adjacent), mask-only audit, RLS acceptance at both contexts, tenant-readable projection boundaries, and the never-raw-reference-to-tenant exposure rule.
- **backend-dev (build lane, not dispatched here):** implements only after the user's acceptance and dispatch of the consuming ticket.
- **Tenant-admin (audience, not owner):** reads the billing-history projection on `/tenant-onboard/billing` once the surface consumer dispatches — masked, own rows only, no raw references ever.
- **project-manager:** owns the README index row flip on lifecycle transitions.

## Context

HEAD measurements (re-verified at this cut, 2026-11-16; never inherited):

- The only money-flow ledger at HEAD is **`tenant.payment_events`** (`apps/core/internal/models/payment_event.go:53-72`; `EventID string` pk at `:58`; `EventType` at `:63`; `BookingID` at `:68`; `ReceivedAt` at `:71`) — a tenant-template dedup ledger for the booking-deposit class (`apps/core/migrations/000029_payment_event_dedup_ledger.up.sql:84`). **No platform-leg SaaS register exists.**
- `000029_payment_event_dedup_ledger.up.sql:84` — the tenant-template A1 ledger; reinforcement of class assignment: tenant-template domain, BookingID-bound, confirms the registry lane is genuinely empty at HEAD.
- `apps/core/migrations/` contains **no SaaS billing ledger** — grep for `invoice|subscription_payment|payment_history|billing_event` returns zero first-party hits; ADR-012c `:242` independently re-measured this at `2debefc51` over the full tree (zero hits); re-measured at this cut.
- `platform_audit_log` + `platform_audit_log_outbox` (`000019`) — an audit evidence class, not a billing-event registry; queried per trace, not per tenant or cycle; not the carrier.
- `B1AuditEvent` (`apps/core/internal/models/public.go:141`) — operator journal, mask-only tuples; not a billing register.
- `public.plans` + `public.plan_manifest` (`000050`/`000051` pairs, landed by TKT-365f) — price reference, not event history.
- **ADR-041 `:168`** — the `public.*` RLS pattern is load-bearing and the `event.id` dedup discipline is recorded there once for all integration ingress; the §Documented note embedded at `:168` assigns the tenant-payment-history ledger to *this same pattern*, pinned to `tenant_id` — this ADR completes that pointer by pinning the object.
- **ADR-041 D11 `:173-191`** — the webhook ingress lanes (tenant lane / platform lane); the platform lane verifies at the same class/marker-boundary discipline; ack-200 on any unknown event type; replay = no-op; uniformly failing taxonomy.
- **ADR-008a D4 `:72`** — `tenant.payment_events` *remains the only money-flow ledger read at HEAD*; the platform never writes into it and never widens it; this ADR does not touch it.
- **ADR-045 row 6a** — platform-leg SaaS billing/webhook ledger: **not present at HEAD**; ingress verb `POST /api/v1/webhooks/platform`; Stripe is the system of record; custody VerdictOnly-adjacent; the retention ruling for this class is owned by product/legal at the `D-2` row and is **not re-decided here**; rows 5/6 name ONE HEAD object both; no platform-leg object exists at HEAD.
- **TKT-316h** (`done`, 2026-11-15, ordinary SaaS subscription lane on the platform's own Stripe account) — the producing lane whose events feed this ledger; its `patchTenant(slug, { plan })`-confirm and attach/swap seams (ADR-012a) are the subscription-side carrier and untouched here.
- **TKT-316i** (`draft`) — the ingress build; binding for this ADR's write path; never dispatched by this file.
- **RLS pattern at HEAD** — the corpus pattern for public tenant tables (citing D10's carrier discipline: `tenant_id` RLS policies in SQL, `SET` policy, isolation tests; cf. `internal/rls/` discipline; the exact policy shape is a build-time Go-first detail, not decided here).

The gap is exactly the sentence in row 6a: **no one records that a SaaS payment happened.**

## Decision

Numbered sub-decisions; nothing not pinned below is a decision of this ADR.

- **D1 — One registry, one writer, insert-only.** The platform-SaaS payment history lives in **`public.subscription_payment_events`** — insert-only, RLS-enforced, platform-owned, one row per ingress-applied event. No other table in any schema may be widened to carry these rows; no second registry is admitted; the tenant-side dedup ledger (`tenant.payment_events`) is untouched; no `UPDATE` is ever issued against this registry (re-application is a new row, never an edit).
- **D2 — Columns pinned (byte-level, add at the migration).** Every column is declared at the migration carrier; no column beyond this set may exist at landing:
  - `tenant_id` — RLS bind, `TEXT`, the tenant reference (as in the D10 carrier; never renumbered);
  - `event_id` — `evt_…` class, `TEXT NOT NULL UNIQUE` (insert-idempotence; one row per Stripe-applied event; the dedup-ledger class);
  - `event_class` — the applied classes governed below: `invoice.payment_succeeded` / `invoice.payment_failed` / `invoice.payment_action_required` / `customer.balance_applied` (closed set at this cut, widening only by future amendment fold);
  - `object_reference` — `in_…` / `pi_…` / `cus_…` / `sub_…` class opaque references — never widens to a secret, a digest, a credential, a card reference, or a bank/IBAN token;
  - `occurred_at` — the provider timestamp of the payment event;
  - `received_at` — server clock at ack of the ingress (never client-supplied);
  - `mode` — `test | live`;
  - `class` — `payment|refund` class only; `transfer` and `charge` and `payout` are **never** this table's values; any other event class is inert at this registry (ack-200, no row).
- **D3 — RLS, pinned.** Tenant context: `SELECT` of own-`tenant_id` rows only, via the public-tables RLS pattern used elsewhere in the corpus (per D10: `tenant_id` binds to the actor's tenant at context time set/connect); platform context: unrestricted `SELECT`/`INSERT`, never `UPDATE`/`DELETE`; isolation tests ship at the consuming build alongside the table (a table with RLS but no assertion ships nothing of value); one denial is one deny row in the platform audit ledger with class `saas_ledger_access_refused`, masking `(tenant_id, class, verdict)`.
- **D4 — The write path (binding sequence) — `verify → dedup → insert → ack`, in one transaction.** (1) platform-lane webhook ingress parses shape only; (2) HMAC verify + timestamp tolerance per D11; (3) `dedup` — `INSERT … ON CONFLICT (event_id) DO NOTHING` against the D10 lane's dedup ledger; empty-returning insert ⇒ already-applied ⇒ ack 200 no-op; (4) a fresh application ⇒ **the `subscription_payment_events` row lands in the same transaction as the dedup insert** — the pair is one atomic act, never separated; (5) ack 200 regardless of dedup outcome; (6) a registry insert failure rolls back the dedup insert (re-apply on the next webhook is a no-op only when the dedup row committed; otherwise retries are free-and-fresh). Table constraint: `UNIQUE (tenant_id, event_id)` is redundant to `event_id` UNIQUE — forbidden (no second unique).
- **D5 — The tenant-readable projection (mask-only).** The `/tenant-onboard/billing` history leg, when built, reads this registry through an RPC/leg owned by its own ticket and binds to: **occurred date class · payment class (`succeeded | failed | action required`) · cadence class (`trial | first | regular | final`) · status class** — never raw references, never amounts, never currencies, never identifiers. This ADR pins the class list only; the surface carrier and its ticket are pinned at dispatch by the user.
- **D6 — Custody + ownership.** This registry is **platform custody, VerdictOnly-adjacent**: it carries no share secret, no webhook secret, no Stripe credential, no PII; it answers one question only (*"this tenant paid at this date, referenced by this `event_id`"*) and holds no capacity to authorize, charge, cancel, or refund; it cannot be queried to produce data useful beyond its own class; it is not a settlement artifact; it is not a dispute artifact; the marketplace-lane money flow never writes here (no tenant->provider transfer class, ever); the SaaS subscription is a platform-owned customer on the platform's own Stripe account (`ADR-041f`-class decision discipline, cited, not re-scoped) and the SaaS register is its history.
- **D7 — Objects that are never in this table.** `card`, `payment_method` (raw card refs), `bank_account`, `billing_details`, `email`, any `k_identity`/`sub_*` identity class, any amount, currency, fee amounts, `metadata`, `line_items`, `tax`, `discount`, `customer_email`, `customer_name`, `shipping`, `receipt_url`, `hosted_invoice_url`, `identifier` of any kind beyond the `D2` references. A row that carries any of these is a custody breach; a build that offers them into this table is defective by this ADR, review-remitted.
- **D8 — Deferred.** All amounts/values storage — mask-only pins this out at cut time; if ever needed, a new ADR; raw object-ref exposure — never; the table name and the class set widening — only by an amendment fold with author + user signoff; the migration number — Go-first chain resolves at the consuming build, never pre-assigned; the backfill ruling — presumptive empty-ledger at landing (no pre-mandate fake rows, no screenshots, no test rows in prod); the retention ruling — **ADR-045 D-2 (product + legal) owns; not re-ruled here**; the projection carrier and page consumer; the platform projection RPC — all pinned at dispatch.
- **D9 — effect and non-effects.** This ADR (i) creates **no** migration, **no** table, **no** code; (ii) re-rules **no** cell of **ADR-041**/ADR-041f/ADR-041h/ADR-041c/ADR-008a/ADR-012a/ADR-045/ADR-012d/ADR-012e/ADR-001/ADR-011a; (iii) dispatches nothing; (iv) the SaaS-lane money rails (`patchTenant`, the attach/swap seam, the 316h/316i dispatch chain) stay as pinned; (v) the residency ruling pins its detail at dispatch by the user — nothing about residency is implied or forbidden here.

## Alternatives rejected

- **Widen `tenant.payment_events` to a platform SaaS register** — rejected: booking-class semantics, `BookingID`-scoped, tenant-template RLS at the wrong strength, widening collapses both lanes and re-violates ADR-008a D4 (never widened, never merged).
- **Use `platform_audit_log` as the registry** — rejected: audit evidence is not a queryable payment ledger; it holds mask-only tuples by design, cannot carry references, and is not RLS-readable for the tenant billing surface.
- **Use `B1AuditEvent`** — rejected: operator journal; wrong class and wrong RLS discipline.
- **Custody the registry inside Stripe's own state (no local ledger at all)** — rejected: the billing surface then cannot render histories, the support lane has no artifact, and the platform's own evidence-of-stewardship evidence is left to the vendor.
- **RLS-off platform-owned register** — rejected: the tenant-readable class was ruled tenant-readable (user, in-session 2026-11-16); RLS is the enforcement Vehicle; a platform-context-only register leaks rows to no one — honest inaccessible; not the ruled shape.
- **A register with amounts and line items (full invoice copies)** — rejected: mask-only; the register answers exactly one question cheaply; invoice-level evidence lives with Stripe (system of record; VerdictOnly) and never duplicates here.
- **`Transfer` / `charge` / `payout` in this registry** — rejected: marketplace-lane classes; this registry is SaaS-lane Book-of-Record of platform custody only; absorbing them would misrepresent the custody boundary.
- **A separate tenant-side `tenant.saas_payment_events` twin** — rejected: one registry, one class lane, no twin; the tenant reads its rows through RLS, same bytes, same table.

## Consequences

What becomes true:

- The platform's ingress lane gains its exact destination for platform-SaaS events; the support class's "this tenant paid?" fact is one `SELECT … WHERE tenant_id = $1 AND occurred_at`, all within the D11 dedup/insert boundary.
- The billing surface (when built) reads an honest, bounded class list;
- Insert-only discipline means the registry can never silently rewrite history;
- The body of ADR-045 rows 5/6a now resolves to a carrier the corpus owns — the "not present at HEAD" disclosure at row 6a is discharged by construction, by this file (no row re-ruled, only by pointer).

What becomes harder / accepted costs:

- Insert-only history carries the re-application row class on purpose (a retry inserts again) — actually false; the dedup skips duplicates before this write; re-application is not a new row. Accepted.
- The closed event_class set (`invoice.payment_succeeded` / `_failed` / `_action_required` / `customer.balance_applied`) excludes currently-relevant classes (`payment_method.attached`, `customer.updated`); extending requires an amendment fold — accepted; no implicit class widening.
- No amount/invoice text ever — accepted as a feature, not a restriction.
- RLS policy authoring at Go-first applies at the build; this ADR requires the isolation tests to ship in the same commit.

## Deferred

| Item | Owner | Blocks | Trigger to revisit |
| --- | --- | --- | --- |
| Migration carrier + `publicModels()` registration of the new Bun models; RLS policy authoring; isolation suite in the same commit | database-lead (Go-first) | the table's existence | The consuming build's dispatch (user-ruled) |
| The widening class protocol (customer.*, payment_method.*, small set only; amendment fold; no scope creep) — any class beyond D2's set | architect + backend-lead + security + user | any row ever lands with a non-D2 class | A live missing-class escalation at the consuming build |
| `/tenant-onboard/billing` history projection RPC (class list, masked, own-rows) | frontend-lead + backend-lead + product | the billing-surface consumer dispatch | The surface's dispatch at the user's ruling |
| Retention ruling (constraint class & band edges) | product + legal (ADR-045 D-2) | any erasure-obligation schedule for this registry | ADR-045 D-2's landing or schedule change |
| Backfill from Stripe lookup — empty-ledger-at-landing is the goal; any backfill is separately ruled | product + backend-lead | any historical-purchase surface text | A support-driven backfill ruling at the user's hand |
| `"Security-graded custody consistency"` evidence pack vs the platform's SaaS account (serial audit of the ledger's referential consistency with Stripe at any point) | security | none structural | Product or legal audit request |

## References

- [ADR-041 — Tenant-admin journey transport](ADR-041-tenant-admin-journey-transport.md) — D10 carrier discipline `:14`+`:168`; `event.id` dedup; public-schema RLS pattern (`:168`), including the embedded pin for the tenant-payment-history ledger — this ADR completes it. D11 `:173-191` — ingress. Cited, not edited.
- [ADR-008a — Connect adoption (tenant-marketplace)](ADR-008a-connect-adoption-tenant-marketplace.md) — D4 tenant-side ledger canonical `:72-74` — never widened, never merged; cited for the discipline not to touch `tenant.payment_events`.
- [ADR-045 — Data privacy and retention](ADR-045-data-privacy-and-retention.md) — row 5 (tenant-side A1 class), row 6 (the same object restated), row 6a (this registry's retention ruling owner = product/legal, D-2); cited only.
- [ADR-012a — plan registry and subscription mechanics](ADR-012a-plan-registry-and-subscription-mechanics.md) — the activation/attach-swap seam owner; cited never re-ruled.
- [TKT-316h — platform SaaS subscriptions lane](https://github.com/csprng-project/csprng/blob/develop/docs/tickets/TKT-316h-platform-saas-subscriptions-lane.md) — landed producer lane (`done` 2026-11-15); anchor named.
- [TKT-316i — Stripe Webhooks slice](https://github.com/csprng-project/csprng/blob/develop/docs/tickets/TKT-316i-platform-webhooks.md) — the ingress build this registry binds to; never dispatched by this file; dispatch owed to the user.
- [ADR-012c — payment method eligibility](ADR-012c-payment-method-eligibility.md) — the zero-invoice-at-HEAD re-measurement citation chain, cited for the empty-class claim.
- Code at HEAD: `apps/core/internal/models/payment_event.go`, `apps/core/migrations/000029_payment_event_dedup_ledger.up.sql`, `apps/core/migrations/000019_platform_audit_log.up.sql`, `apps/core/migrations/000050_plan_registry.up.sql`, `apps/core/migrations/000051_plan_manifest.up.sql` — verified at this cut.

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades this ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+..F`, `B−` floor. Each reviewer grades its own half; the overall grade is the lowest half.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context | <A+..F> | <the tree-state facts cited verbatim-verified — this file claims none without a verify-at-dispatch pointer, or re-verified inline here> |
| B — Goal | <A+..F> | <the pinned one-question registry; tenant-readable ruling; platform-owned ledger — answers whether the pin absorbs the billing page render or falls silent> |
| C — Substance | <A+..F> | <each of D1–D9 reachable/expressible — the one unexpressible clause (the D4 transaction with the dedup insert) named honestly or rejected> |
| D — Alternatives | <A+..F> | <Alternatives rejection set is argued by reference; a rejected option without a reason is not a decision> |
| E — Deferred | <A+..F> | <any Deferred row without owner/block/trigger over claim cells — carrier, retention, backfill, projection all pin owners> |
| F — Exposure | <A+..F> | <any exposure not fail-closed: raw reference to tenant; amount anywhere; transactional non-atomicity; RLS skip on either context — this file passes only on none> |

Review record:

| Date | Reviewer | Verdict | Notes |
| ---- | -------- | ------- | ----- |
| (cut 2026-11-16) | Supervisor (author) | draft cut | Not submitted; three halves owed at review; acceptance is the user's alone. |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-16 | **ADR-041e cut (draft) — the platform-SaaS payment-history registry: `public.subscription_payment_events`, insert-only, RLS, platform-owned, tenant-readable projection; D10/D11 `verify → dedup → insert → ack` binding; mask-only everywhere except D2's references; carrier and retention deferred; dispatch never implied** | The user asked (2026-11-16, in-session 2026-11-16): “public.* should at least have a registry for SaaS payment history eg ‘this tenant paid at this date referenced by this event id’. which ADR owns this” — answered by measurement: row 6a of ADR-045 pins the class as not-present-at-HEAD-OWNER and the pattern EXISTS at D10 `:168` embedded-pin; the SaaS producer landed (TKT-316h `done`); the ingress lane is cut (TKT-316i) with nowhere to land; the billing-surface consumer has nothing to read. User rulings in-session: (1) lettered sibling of ADR-041 — not a fresh ADR, not a fold; (2) both readers — platform and tenant — RLS-enforced; (3) object references — Stripe's, platform-only, referenced by id only per masked discipline; tenant projection never carries raw references; (4) design-first, ticket-later. | Owning it under ADR-045 row 6a in place (rejected — row 6a is a class row in a custody matrix; an authoritative pin living inside a custody matrix column is not a design); a fresh ADR (rejected — user ruled lettered sibling); folding into ADR-041 itself (rejected — ADR-041 is byte-frozen; this is exactly the sibling form ADR-041 binds to post-charter amendments); making it tenant-writable (rejected — platform custody by D3; no tenant write path ever for this registry); not cutting and waiting (rejected — ingress freezes shape: this cut runs before TKT-316i dispatches). |
