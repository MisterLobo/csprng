<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316i — Stripe Webhooks slice (endpoint lifecycle + event dedup)

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** architect
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); (pending) backend-dev (implementer); (pending) backend-testing (testing); (pending) security (QA static); (pending) backend-lead (QA code review); (pending) backend-lead (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) — family governor; this ticket is Slice I: the Stripe Webhooks initial integration (D12 row 1a).
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — D11 (endpoint lifecycle, webhook ingress, signature + dedup contract; `/api/v1/webhooks/stripe/<whp_uuid>`), D10 (Transit secret cipher; RLS storage in `public` schema), D12 row 1a (initial-5: Stripe Webhooks); [ADR-008](../adr/ADR-008-payment-provider.md) — signature verification obligations.
- **Depends on:** TKT-316h (SaaS subscriptions lane — webhook events drive its projection), **TKT-156b (hard prerequisite — dispatch + landing; see 2026-11-13 decision-log row; user ruling 2026-11-13)**, TKT-156c (cutover/decommission — future family).

## Goal

Tenant-scoped and platform-scoped Stripe webhook **delivery** works end-to-end: endpoints created under a tenant or the platform lane are stored Transit-ciphered in the `public` schema with RLS, are registered with Stripe, and verified inbound events reach the consumer seam with persistent `event.id` dedup; events delivered outside the whitelist resolve as `200 no-op recorded`, never as a tenant denial.

## Background / context

- D12 row 1a pins: Stripe Webhooks as an initial integration; Connect account lifecycle, endpoint test/payout round-trip, subscription events — under D11's shared ingress (`/api/v1/webhooks/stripe/<whp_uuid>`); `we_/whp_` opacIds per endpoint; `whsec_*` captured at creation (atomic, encrypted, never returned); one endpoint per (mode × integration × lane) — mode toggle test↔live.
- No webhook code exists: no `we_`/`whp_` types; no dedup table; no webhook secret capture points; no endpoint registration seam anywhere in the tree.
- D10 binds per-tenant Transit keys; webhook secret material stays inside the flexible endpoint module — never exposed to the browser, never serialized above the edge.

## Scope

- In scope:
  - **Public-schema models** (`public.*`, Bun): `WebhookEndpoint` (table `public.webhook_endpoints`) — columns: `id (whk_*)`, `tenant_id uuid nullable`, `mode (test|live)`, `type (stripe|smtp)`, `whp_uuid unique (the route hint)`, `secret_ciphertext (binary)`, `endpoint_hint`, `active_status`, `event_count (counter)`, `created_at/updated_at`, `retire_after null|timestamptz`; `unique(mode, type, lane)` partial unique index works tenant-scoped AND platform-scoped (two rows max for any two-lane pair).
  - **Migration**: Go-first chain — model → AutoMigrate dev stamp → `./cmd/migrate diff` generated migration + `.down.sql` in the same commit; `schema-erd.md` in the same commit.
  - **Endpoint lifecycle (D11)**: register with Stripe via `stripe-go` at endpoint creation (testmode default); rollback the record on failure; the endpoint hint is `whp_<uuid>`; `whsec_*` transit-ciphered persisted once into the endpoint row.
  - **`POST /api/v1/webhooks/stripe/<whp_uuid>`** (gateway ink or gateway-adjacent Next route handler): verify signature + 5-minute tolerance; route to the Stripe Webhooks consumer seam (one new function in the core `internal/payments` module); behavior per lifecycle state; bad/unknown signature → uniform 4xx no detail; valid signature + unknown event type → 200 no-op recorded (never an error path for Stripe); replay (`event.id` already recorded) → 200 no-op.
  - **Allowlist**: initial event types = `customer.subscription.*`, `invoice.payment_succeeded`, `invoice.payment_failed`, `charge.dispute.created`, `charge.dispute.updated`, `charge.dispute.closed`; additions by new ticket, not broadening here.
  - **PM CI/test**: `stripe-mock`-backed local handshake test — local webhook spec asserts signature verification + dedup on recorded `event_ids`; 412 unknown event → 200 no-op recorded with ledger row.
  - **Entitlement feeding TKT-316h**: an in-repo pointer irreferences `connect_status`/`subscription_status` — no plumbing yet (consumer lands when 316h wires).
- Out of scope / non-goals:
  - Live-mode rotation windows, multi-region dedup replication, event replay tooling for ops; decommission/kill-switch (TKT-156c).

## By-addition clarification (2026-11-19 re-cut)

Per the 2026-11-13 sequencing ruling (decision log, this file) and the corpus discipline this fold is **by addition, never by erasure**. The two noted internal inconsistencies resolve as follows:

- **A — Endpoint registration is `stripe-go`, rides TKT-156b's seam; verify/consumer never imports anything.** The `Implementation details` item 6 line "No upstream fetch … no stripe-go" was pinned against the economics of the 2026-11-12 cut and is narrowed by this addition: it binds **only** the verify/consumer build and the unit/mock harness (no stripe-go client construction in this ticket's verify path; no stripe-go-driven simulation in tests — stripe-mock or canned envelopes only). The **endpoint registration** — creating the `we_…` — calls Stripe **at endpoint creation only**, through **TKT-156b's construction seam** (`internal/payments`; fail-closed at construction; `Credentials` per instance; pinned API version; one Stripe-facing client per instance there); there is no other Stripe-speaking path anywhere in this ticket at close.
- **B — "No webhook code exists" is narrowed by addition to ingress/registry/ledger/type-set.** The Background pin reads at this re-cut as: zero `public.webhook_endpoints`, zero `public.webhook_events`, zero `whp_`/`we_`/`whk_` types, zero ingress route, zero handler, zero dedup lookup at HEAD `3dfdeb7be`. The two named carriers that DO exist and are **not** webhook code in that sense are: (i) TKT-156b's per-instance construction seam carrying `webhookSecret` (`apps/core/internal/payments/account.go`; constructed for credential validation only; never read for verification at this ticket's dispatch); (ii) the deploy-time platform provisioner's `STRIPE_WH_SECRET` documentation/config ladder (`apps/core/internal/catalogprovision/custody.go`, `ac9_test.go`, `apps/core/internal/config/config.go:56`) — never an ingress, never a decoder, never on 316i's lane. Any reader at dispatch verifies the narrowing by grep before implementing.
- **C — Scope and Plan reconcile with A and B; nothing edited in place.** `Scope` and `Implementation details` keep their bytes at every line (their statements were never wrong about the pin as written in the pre-straight cut — item 6 was read with item 3; this appendix carries the reading). The ACs are unchanged at every byte. The sequencing ruling's prerequisite — TKT-156b landing — is met at this re-cut's HEAD (TKT-156b closed 2026-11-14; `internal/payments` seam verified above).
- **D — event whitelist stays pinned.** `customer.subscription.*`, `invoice.payment_succeeded`, `invoice.payment_failed`, `charge.dispute.created|updated|closed` stand unchanged; widenings or additions ride new tickets, never this one; every AC4 evidence row names the carrier of the stripe-mock evidence honestly (the `stripe-mock` binary vs a canned-envelope test).

Supersedes by addition only: the Background "No webhook code exists: no `we_/whp_` types; no dedup table; no webhook secret capture points; no endpoint registration seam anywhere in the tree." line (narrowed per B); `Implementation details` item 6 unqualified clause (narrowed per A). No other byte changes; ACs verbatim; this ticke's pre-flight owes ACCEPT at this resulting HEAD before any `Status` flip.

## Implementation details

1. New public-schema table `webhook_endpoints` (NOT tenant-schema resident — tenant binding is nullable column so platform-lane endpoints live together): columns = `id text primary key` (the `whk_...`), `tenant_id uuid nullable`, `mode text notnull (`'test'|'live'`)`, `type text notnull (`'stripe'|'smtp'`)`, `whp_uuid unique`, `secret_ciphertext bytea notnull`, `endpoint_hint text`, `active_status text notnull (`'disabled'|'test_only'|'live'`)`, `configuration_version bigint notnull default 1`, `created_at timestamptz notnull default now()`, `updated_at timestamptz notnull default now()`, `retire_after timestamptz nullable`. `unique(mode, type, lane_scope)`-style partial unique index: `unique(mode, type, tenant_id) where tenant_id is not null` and `unique(mode, type) where tenant_id is null`.
2. Wire-anchor paths: NO new gateway anchor added in this slice; verification is ingress-side in the existing `tenant-accept`/`tenant-journey` path. The route is `…/v1/webhooks/stripe/<whp_uuid>`; ops verifies (`whsec_…` cipher decoded through Transit inside the consumer) then beats the event to core's consumer seam.
3. Consumer signature shape: `VerifyStripeSignature(rawBody []byte, whsec string, timestamp int64) error` — unit test with bare `whsec_test_...` vectors.
4. Event dedup: `webhook_events` row with `tenant_id uuid nullable`, `event_id text notnull unique`, `event_type text notnull`, `raw_hash text notnull`, `received_at timestamptz now()`; `STRIPE_EVENTS_BOUNCE=in-process` env (NOT `db-persisted`) for test-mode speed.
5. This ticket does NOT build the Stripe consumer. It builds the `webhook_endpoints` table + ingress verify + persist-or-noop of inbound webhook events; the CONSUMER is a separate ticket.
6. No upstream fetch: no `stripe-go` / `stripe[\_stripeGo]`, no test-mode simulators get built by this task; a bare test-mode local verify of `whsec_test_…` signature is part of AC4-b.
7. Unique index constraints on `EventType`+`tenant_id` (tenant-scoped) and `EventType`+`mode`+`tenant_id` (multi-scope) — pinned intentionally in migration SQL.
8. Test-mode E2E: `curl -X POST -H 'Stripe-Signature: t=...,v1=...' -d '{"id":"evt_test_1","type":"invoice.payment_succeeded"}' localhost:3000/v1/webhooks/stripe/…|` returns `{"ok":true}`; `404` when `<whp_uuid>` unknown.
9. Product-can't-run-tests guarantee: no live key, no `whsec_live_` literal; all test values are obviously test-shaped.
10. Gate continuity: this ticket lives under the same ADR-041/D11 receipt verification ledger as TKT-156b/TKT-156c; the migration uses the same Go-first chain; ERD refresh included.
11. Files almost certainly: `apps/core/internal/payments/webhooks.go` (verify + ingress), new model `WebhookEndpoint`, `apps/core/migrations/*.sql`, a brief `docs/tickets/TKT-CCCC-webhook-rls.md` for the RLS side-cast (deferred with the webhook ticket).

## Acceptance criteria (pins for implementers)

- [ ] AC1 — Migration lands with models (Go-first); `.down.sql` rolls back cleanly on a scratch venue.
- [ ] AC2 — `go build ./cmd/core` exits 0; `go vet ./internal/...` exits 0.
- [ ] AC3 — Unit suite green: signature verified (valid/invalid), timestamp ±5-minute tolerance honored, replay dedup (`event.id` unique constraint wins races — one wins, loser no-op), whitelist check (unknown event → no action, no error surface), tier-route table per `we_/whp_` pair.
- [ ] AC4 — Venue evidence filed on this ticket's `## Verification`: Playwright + testmode or stripe-mock pass, network log evidence, RLS readback for the dedup ledger through the suite-proven projection: first delivery records; replay no-op visible in `onesignal` row shape.
- [ ] AC5 — Doc-integrity gate exits 0.

## Plan

1. Cut `draft`; pre-flight (security + backend-lead lanes; fix→ACCEPT; cap 10).
2. Schema + migration; endpoint lifecycle; webhook ingress; dedup ledger; gates; venue replay; close; Index + parent map SHA rows.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Endpoint lifecycle via `stripe-go` or thin HTTP, no SDK dependency wizardry beyond the chosen minimal adapter | `stripe-go` is the existing dependency direction of the repo (Stripe adapter, TKT-156b); RTL stays within the same crypto PKI; no new dependency introduced per license-policy. | Thicker SDK (rejected: no existing SDK shape supports `we_/whp_` endpoint hints; D11's `whp_uuid` shape is repo-pinned). |
| 2026-11-12 | Uniform 4xx on signature failure; 200 no-op on unknown event type | Uniform-deny-failure per ADR-041 D12/D11 — Stripe retries 5xx but not 4xx for permanent failures (it does spawn a retry storm otherwise); not burning the Stripe account with synthetic errors is the discipline. | 4xx on unknown event (rejected: causes storm + blacklists the endpoint). |
| 2026-11-13 | Sequencing ruling (user, 2026-11-13): **TKT-316i cannot land before TKT-156b lands** — 156b upgraded from "live-mode pattern reference" to a hard prerequisite (dispatch + landing) | 156b owns the single stripe-go client construction seam this lane depends on: pinned API version, per-instance `Credentials`, Transit-untouched custody at the construction seam — 316i's endpoint *registration* (`stripe-go` at endpoint creation) needs exactly that seam, and building a second one forks the Stripe surface the tickets share by construction. Signature verification is likewise single-seam architecture: `internal/payments` owns the verify primitive; 316i wires it, never re-derives it (item 3's `VerifyStripeSignature` is to be reconciled against 156b's verify path at review, not invented afresh). The staging venue + testmode-key custody owner (156b `## Deferred` (ii)) is the same unknown for both lanes — 316i AC4's venue evidence cannot predate that assignment. 316i's own decision log cites 156b as "the existing dependency direction of the repo (Stripe adapter, TKT-156b)" this ruling makes explicit. Stripe-go license evidence recorded 2026-11-13 (MIT © 2014– Stripe, Inc., primary-source fetch, Supervisor) — adoption mechanics stay with 156b. Note for the pre-flight pass: the 2026-11-12 cut is internally inconsistent in two places (the endpoint-lifecycle 'register via stripe-go' line vs the 'No upstream fetch: no stripe-go' + item 6 exclusion), and Ruled files: this amendment does not re-cut 316i; it only records the ordering ruling. The re-cut belongs to 316i's own promotion review pass. | Independent parallel dispatch of 316i as cut (rejected: forked Stripe client construction, duplicated verification seam, duplicate testmode credential custody, contradiction between "register with stripe-go" and "no stripe-go built by this task" would ship as one ticket); landing 316i first and pattern-following 156b differently (rejected: the seam is upstream of the ingress in custody terms — ingress verified events arrive through the same client the registration wrote; ordering is structural, not stylistic); splitting the client seam out into a new sibling ticket now (rejected: 156b IS that seam — it just needs to land; a sibling would be ticket laundering). |
| 2026-11-19 | **F-RECUT — the two noted internal inconsistencies corrected by addition (per the 2026-11-13 ruling's explicit assignment to this pass) at `3dfdeb7be`-pending this commit** | Folded at `## By-addition clarification (2026-11-19 re-cut)` (this file): (A) endpoint registration is `stripe-go` at endpoint creation only, riding TKT-156b's seam (never in verify/consumer; no second Stripe surface); the item-6 clause narrows to the verify/consumer/harness build only; (B) "no webhook code exists" narrows to zero ingress/registry/ledger/type-set at HEAD — the two carriers that exist and are never webhook-code-in-that-sense are named in-file (156b's per-instance `webhookSecret` at `apps/core/internal/payments/account.go`; the catalogprovision deploy-time `STRIPE_WH_SECRET` ladder at `custody.go`/`ac9_test.go`/`config.go:56`); (C) Scope/Plan/ACs keep their bytes — nothing is erased; the sequencing ruling's prerequisite (TKT-156b landing) is met at this re-cut's HEAD (closed 2026-11-14); (D) the event whitelist is unchanged — change by new ticket only. | Editing the conflicting clauses in place (rejected — append-only; the ruling assigned addition, never erasure; the 2026-11-13 ruling named its own re-cut assignment to this pass); re-deriving verify (rejected — the internal/payments verify primitive is ONE seam; the re-derivation rejection is recorded at the 2026-11-13 row and stands); postponing the re-cut to the review lanes (rejected — the lanes review at this HEAD; an unfolded conflict they must spend a round on is a round burned); renumbering the ACs (rejected — ACs frozen as cut) |

## Files touched (plan)

`apps/core/internal/models/public.go` (new `WebhookEndpoint`), migration files, `apps/core/internal/payments/` (endpoint lifecycle + verify + dedup consumer), `proto/csprng/tenant/v1/tenant.proto` (additive `ListWebhookEvents`/`CreateWebhookEndpoint` if exposed; otherwise RPC handshake plumbing for the adapter), `apps/ops/TenantJourney/*.cs` (audience-gated webhook config REST anchor), docs, docs/sessions

## Verification

To be filled per AC4.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | D12 row 1a; blocked until pre-flight clears. |
