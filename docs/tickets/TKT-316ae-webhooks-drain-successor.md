<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316ae — webhook drain successor: `webhook_events` → entitlement-projection telemetry (child of TKT-316)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** project-manager (cutter) — **dispatch owed to the user; nothing below dispatches at this HEAD**
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-19); (pending) backend-dev; (pending) backend-qa/security; (pending) QA + code review; (pending) team lead (close verdict)
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)
- **Linked ADRs:** [ADR-012a](../adr/ADR-012a-plan-registry-and-subscription-mechanics.md) — D6 (single granting path: webhook never grants/revokes entitlement), D3/D8 (audit-of-record; nightly reconcile; never runtime mint) · [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) — webhooks corroborating telemetry, never the trigger (raw webhook never flips lifecycle state) · [ADR-008a](../adr/ADR-008a-connect-adoption-tenant-marketplace.md) — D3 (VerdictOnly ceiling for money-flow rows), D6 (SaaS lane unaffected) · [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — D6/D10.1 (RLS) · [ADR-047](../adr/ADR-047-stripe-port-family.md) — D4/D-Ext-Sub; the subscription port this drain feeds
- **Linked tickets:** [TKT-316i](TKT-316i-stripe-webhooks-endpoint-lifecycle.md) — the ingress; this ticket drains what it writes · [TKT-316h](TKT-316h-saas-connect-subscriptions.md) — done; the subscription lane this feed corroborates · [TKT-316ad](TKT-316ad-tenant-lane-endpoint-creation.md) — endpoint creation successor (dispatch-owed) · [TKT-316ac](TKT-316ac-webhooks-platform-lane.md) — platform-lane successor (dispatch-owed)
- **Created:** 2026-11-19
- **Linked sessions:** `docs/sessions/2026-11-19.md`

## Goal

When this ticket closes, the verified webhook events that TKT-316i persists to `public.webhook_events` are projected into the entitlement read plane as pure corroborating telemetry: a drain process/job reads `webhook_events`, resolves tenant attribution for tenant-lane rows (platform attribution otherwise), writes at most the documented derived facts (`subscription_status` corroboration, `account_onboarded`-class onboarding-flip marker — both defined at dispatch), and emits drift alerts on divergence from the tenant record — never mutates plan state, never enters or exits any lifecycle transition, never grants, downgrades, or revokes anything.

## Background / context

Measured at HEAD at this cut:

- **Nothing exists to drain yet.** TKT-316i is a draft at this cut; TKT-316h landed its projection at `SubscriptionStatus` on the tenant record (mask-only) but no webhook ingress exists anywhere in the tree; no candidate drain exists.
- **The corroboration laws bind regardless**: ADR-012a D6 — exactly one granting surface, the `patchTenant({plan})` confirm at the attach/swap seam; the webhook never grants or revokes; ADR-011a — raw webhook never flips `past_due`, never exits it, never enters/exits the two-phase lifecycle machine. This ticket is the only place those laws must be enforced at the drain boundary.
- **The drain's job is telemetry, not authority**: its useful outputs are (a) drift/divergence alerts between projected Stripe state and the tenant record, (b) an evidence/audit trail of corroborating facts, (c) no outward effect anywhere.

## Scope

- In scope:
  1. A drain component (process or job; dispatch-time decision) reading `public.webhook_events(mode, lane)` with a cursor (e.g., `received_at, event_id` ordering — deterministic; strict once).
  2. Attribution resolution for rows: tenant-lane rows join `public.webhook_endpoints.tenant_id` (via the endpoint's `we_id`/hint captured at the 316i/ad boundary; the join happens in-drain, never at ingress); platform-lane rows carry no `tenant_id` and attribute to the platform scope.
  3. Projection writer that updates the tenant record **only** as corroborating-telemetry cells (mask-only; never the plan key; never entitlement: reading `subscription_status` is permitted; writing entitlements is out of bounds).
  4. Divergence alert emitter: on mismatch (Stripe says `active`, record says `wizard_in_progress`; account deauthorized marker on record tracked by 041c), emit one alert row with the pinned tokens; optional weekly digest; never a write path outside its own projection step.
  5. RLS discipline inheritance: the drain runs under a defined role/context; isolation tests carried from TKT-316i are re-run here for the read projection.
- Out of scope / non-goals:
  - **No entitlement grant, downgrade, or revoke ever** — the confirm path only (ADR-012a D6).
  - **No lifecycle transition** — the drain never touches `past_due`, `suspended`, `deleted` — ADR-011a.
  - **No money** — nothing kine here; no refunds, captures, disputes, or payouts.
  - **No endpoint creation/rotation** — TKT-316ad/316ac (never this lane).
  - **No live keys at any venue; no live mode at this cut.**
  - **No consumer webhook API exposure** — internal drain only; "no RPC/REST surface at this cut" unless dispatch rules otherwise.

## Requirements (binding implementation rules)

- **R1 — The drain's entitlement carry-set is the empty set.** Never reads or writes `plan`, `subscription_plan`, entitlements, gating cells, or admission decisions; every path to enable/disable anything on the tenant is forbidden here. Supersedes: none.
- **R2 — The drain's transition carry-set is the empty set.** Never reads or writes `status`, `past_due`, `waiting_for_payment`, `suspended`, `deleted`, nor triggers/reschedules on lifecycle; ADR-011a binds absolutely. Supersedes: none.
- **R3 — One drain, one cursor, one writer — deterministic and replay-safe.** Replay yields identical projection rows (idempotent writes only); duplicates collapsed by `event_id` at the drain; no backfill possible without a new dispatch ruling. Supersedes: none.
- **R4 — Attribution is resolved in-drain via the endpoint row; no joins at the ingress; never an ambient resolver.** A tenant-lane event attribute to exactly one tenant; platform-lane events attribute to no tenant; absent/ambiguous attribution yields an alert row only, nothing projected. Supersedes: none.
- **R5 — Audit chains ride this lane too.** Every projection write emits one `(lane, scope, integration_type, event.id)`-class attribution row before the write; failure refuses the write (fail-closed consistent with the ingress's F-12 pin). Supersedes: none.
- **R6 — Probes/inspections are read-only.** Venue reads never mutate; `schema-erd.md` refreshed if any table shape lands. Supersedes: none.

## Implementation details

- **Drain placement (draft).** Likely a Temporal activity at the shared namespace or a core-internal worker loop; exact placement is dispatch-time decision; the read tx has `READ ONLY` hints when evaluating the row set; never drain during a venue-wipe rollover; venue replay at 15432 suggested at dispatch.
- **Cursor.** Stable monotone cursor on `(received_at, event_id)`; snapshot reads; writes are upserts or no-ops keyed by cursor position; no partial-batch silent drop on crash (retry-up-front observable drift, no skip).
- **Projection columns.** Dispatch-time rows: `subscription_status` (mask-only), `tenants.subscription_something_enriched`-class cells only if the dispatch ruling names them; no new entitlement cells cut here.
- **Alert.** One alert per mismatch row (typed `subscription_divergence` unpinned here — naming rides dispatch), with the corpus's alert sink (the existing `internal/audit` family used elsewhere).
- **Open at this cut, never invented:** drain placement (Temporal vs in-process); projection schema details; drift-alert token vocabulary; the RFC triggers; the venue manifest for 15432 readbacks.

## Acceptance criteria

- [ ] **AC1 — the drain never grants or revokes entitlement (R1).** Evidence: grep of the drain's diff shows no write to `plan|entitlement|subscription_plan`; tenant projection changes touch only corroborating-telemetry cells; a forced mismatch test yields an alert, not an entitlement flip.
- [ ] **AC2 — no lifecycle edge is taken by the drain (R2).** Lock-token audit: grep for the machine's edge tokens on the drain's write path yields zero hits; forced ambiguous events path yields no `past_due`/`waiting_for_payment` mutation.
- [ ] **AC3 — replay idempotent (R3).** Drain ten times in a row against a seeded scratch venue; each cycle's projection is byte-identical; zero duplicate alert rows after dedup.
- [ ] **AC4 — attribution join correct (R4).** Unattributable rows → alert row only; zero projection writes; positive rows attribute to exactly one tenant; cross-tenant join ambiguity refused and logged.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-19 | **Cut as `TKT-316ae` — the webhook drain/successor; draft; dispatch owed to the user** | Both pre-flight halves required (architect R-11/B-2, security S-18's carrier note) that the TKT-316i-gate convergence name a successor with a resolver/id — not an unowned Deferred; the drain is the only load-bearing consumer of the webhook ledger; ADR-012a's corroborating-telemetry leg must have its named home. | Templating this as an empty ticket family stub (rejected — stub family tickets are orphans waiting to be forgotten); folding into TKT-316ac (rejected — the platform-lane ticket owns ingress custody, not the projection; one lane, one close bar); folding into TKT-316h (rejected — 316h closed done 2026-11-15 with its A-floor review; re-opening it here would re-enter a closed A-floor lane); deferring to "some later ticket" without a file (rejected — the halves both explicitly ruled this block; an unresolvable Deferred is a blocking defect) |

## Verification

To be pinned at dispatch.

## Risks / open questions

- Drain placement — own dispatch ruling; Temporal vs worker determined at cut of this ticket's repo layout at dispatch.
- Divergence-alert sink — which durable alert row (`internal/audit` precedent vs a dedicated alerts table); ruled at dispatch.
- Whether the projection writes `tenants.subscription_status` (mask-only corroboration) vs a separate corroborating cell — dispatch decision; never settled at this cut; expected to ride TKT-316h's carrier precedent.
- Re-queue on sink outage — dispatch-time vs the periodic nature of the drain (the drain's replay-idempotency contract means recovery is a re-read, not a state recovery).

## Audit

To be written at dispatch.

## Files touched (TKT-316ae)

| File | Date | Commit |
| ---- | ---- | ------ |
| (draft commit — this file's cut) | 2026-11-19 | (this commit) |
