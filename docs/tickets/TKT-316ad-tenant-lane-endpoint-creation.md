<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316ad — tenant-lane Stripe webhook endpoint creation at the Connect-flip boundary (child of TKT-316)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** project-manager (cutter) — **dispatch owed to the user; nothing below dispatches at this HEAD**
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-19); (pending) backend-dev; (pending) backend-qa/security; (pending) QA + code review; (pending) team lead (close verdict)
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)
- **Linked ADRs:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — D11.8 (single-use restricted-scope ensure grant; discarded at the call), D11.9 (no local mint of signing material; Stripe mints), D11.10 (atomic whsec capture at creation), D10.1/D10.3/D10.4/D10.5/D10.7 · [ADR-041c](../adr/ADR-041c-tenant-mor-onboarding-artifacts.md) — accepted (user, 2026-11-14); D1 (Connect event taxonomy pinned at TKT-316i's lane — endpoint registration rides this lane's successor), D-Routing (the public spoke at the gateway ingress; owner backend-lead; trigger TKT-316i's dispatch/landing) · [ADR-008a](../adr/ADR-008a-connect-adoption-tenant-marketplace.md) — D2 (platform holds no standing tenant credential), D3 (VerdictOnly ceiling) · [ADR-008](../adr/ADR-008-payment-provider.md) — Stripe-only
- **Linked tickets:** [TKT-316i](TKT-316i-stripe-webhooks-endpoint-lifecycle.md) — tenant-lane ingress/verify/dedup; this ticket creates what 316i serves; deferred by addition at the 2026-11-19 round-2 fold (F-10, reviewer B-1 option (b)) · [TKT-156b](TKT-156b-stripe-adapter-live.md) — the construction seam (done 2026-11-14) · [TKT-316b](TKT-316b-tenant-admin-onboard-integrations-build.md) — the integrations build (done) · [TKT-316r](../tickets/TKT-316r-wrap-plus-market-kek-custody-dual-commit.md) — the paste-wrap custody precedent for the Integrations page's restricted-material handling
- **Created:** 2026-11-19
- **Linked sessions:** `docs/sessions/2026-11-19.md`

## Goal

When a dispatch of this ticket completes, the tenant-lane webhook endpoint is created atomically at the moment the tenant's Connect account becomes operative — by the **single-use restricted-scope ensure grant** presented by the operator of the Connect-flip ceremony (not persisted, not Transit-wrapped, not logged, never an unrestricted key) — the endpoint's `we_…` is captured, its `whp_<uuid>` hint rides on the row minted under the ADR-041c flip flow, and the whsec is Transit-wrapped under the tenant Transit key and persisted with the endpoint row in one transaction-ish boundary; TKT-316i's ingress then delivers on that hint with no further creation code anywhere.

## Background / context

Measured at HEAD `9ffb98c8`:

- **ADR-041c is accepted** (user ruling 2026-11-14; D-Routing: the public spoke at the gateway ingress, owner backend-lead, trigger TKT-316i's dispatch/landing). The onboarding flip is where a tenant's Connect account becomes operative — there is no Connect account at this HEAD today; no tenant-lane endpoint exists or can exist until the flip lane mints one.
- **ADR-041 D11.8 footnotes the disjoint from D2** — the one standing exception to "platform holds no standing tenant credential": a **single-use, restricted-scope ensure grant** (read/write webhook endpoints only, never an unrestricted key; discarded at the ensure call; OAuth-Standard flavor at ordinary Connect onboarding). That grant is the only permissible authorizer of an endpoint mint; the platform never holds it as a standing capability.
- **TKT-316i at this HEAD ships ingress only** — after the 2026-11-19 pass-3 fold (this cut's sibling), 316i's scope closes at ingress+verify+dedup+ledger+attribution+migration; **endpoint creation is explicitly out of that cut** (F-10 resolved as deferral (b); `docs/tickets/TKT-316i-stripe-webhooks-endpoint-lifecycle.md` `## By-addition clarifications 2026-11-19` pass 3).
- **The integrations page** (`apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx`) currently only wraps a restricted key LOCALLY and relays a blob (`{ct, wrap_kid}`) — the market wrap; it never calls Stripe; it mints nothing today.
- **Endpoint creation cannot ride any later admin action trivially**: the row must exist at the first real Connect event; the flip ceremony's completion boundary is the latest correct moment.

## Scope

- In scope:
  1. The endpoint-creation step at **the Connect-flip completion boundary** (the moment the ADR-041c flip yields an operative Connect account for the tenant): at that moment, under the flip's own authority, the platform performs the **single-use ensure** call against Stripe: create endpoint → capture `whsec_` at creation → Transit-wrap under the tenant Transit key → persist one `public.webhook_endpoints` row (`tenant_id` set; `active_status` machine-flipped to live only after persist, or `test_only` in testmode) → flip `active_status`.
  2. The endpoint creation rides **ADR-041c's flip lane** — the operator is the `b2.org_admin` (FA) operator of the flip ceremony, or the platform acting at the flip's completion boundary per the flip lane's own handler signature pinned at that lane's dispatch; this ticket does not introduce a new audience.
  3. The endpoint carries `whp_<uuid>` uniquely (minted at creation; rides the ADR-041 D11.4 discipline verbatim); `we_id` text unique; `connected_account_id` from the flip (`acct_…`, stored on the endpoint row — the D11.7 candidate-selector's fallback).
  4. RLS isolation tests ride this cut (tenant A ≠ tenant B; `app.current_tenant` mismatch ⇒ zero rows) on the same venue discipline — pg15432/`csprngtest`, scratch db named at dispatch, never 5432.
  5. The compensation pattern (identical to 316i's creation discipline): on any failure after Stripe's 200, a compensating delete of the just-created endpoint; never an orphan endpoint whose hint resolves to nothing.
- Out of scope / non-goals:
  - **No tenant-side secret custody changes** — the whsec captured is wrapped at the moment of creation under the tenant Transit key; no key returns to any browser; no plaintext ever persists.
  - **No platform-lane work** (TKT-316ac owns that lane).
  - **No consumer or projection work** — the webhook drain rides its own successor (TKT-316ae at cut).
  - **No flip-mechanics changes at the integrations page** beyond the creation step ride; the integrations page's own handler remains its lane's.
  - **No webhook ingress or verify code** — TKT-316i owns ingress; this cut mints the target.
  - **No live keys at any venue** until the dispatch ruling authorizes (testmode/create-mock only).

## Requirements (binding implementation rules)

- **R1 — The ensure grant is single-use; read/write webhook endpoints only; never unrestricted; never an unrelated scope.** Authorization rides the flip ceremony; the grant is created at the call, used once, discarded; it is never Transit-wrapped, never logged, never persisted, never echo'd to any surface, never reusable; an absence or any other grant shape refuses the creation. Supersedes: none.
- **R2 — whsec is captured at creation only.** The material enters only at the Stripe endpoint-creation response; plaintext never leaves the creation frame; the row carries ciphertext only; decrypt at use only in Core at verification; decrypt writes one attribution row `(lane='tenant', tenant-or-platform scope, integration_type, event.id)` per decrypt; audit failure refuses the delivery. Supersedes: none.
- **R3 — The `whp_<uuid>` hint is an oracle-proof routing token.** Random opaque id minted at creation; never a guessable value; never logged outside the endpoint table; live-patching is Stripe-POST-or-never. Supersedes: none.
- **R4 — Creation ordering.** Stripe endpoint-create → capture `whsec_` → Transit wrap → INSERT row (`active_status='disabled'`) → flip to `live` (or `test_only`) **in the same transaction-ish boundary**; any failure after Stripe's 200 triggers a compensating Stripe DELETE of the just-created endpoint — never an orphan firing into verify-closed doors. Supersedes: none.
- **R5 — RLS isolation tests same-commit.** Enable both, force RLS, USING-only policies, `app.current_tenant`-first predicates, tenant A ≠ tenant B by construction, absent context yields zero rows everywhere; isolation tests in the same commit as any table or migration this cut lands. Supersedes: none.
- **R6 — The public endpoint route family is only ever attached to the flip boundary; no standalone `/v1/integrations/...` leg mints an endpoint from a standing call.** Supersedes: none.
- **R7 — No endpoint rotation at this cut** — creation only; re-hint rides its own ruling (none governing this lane per ADR-041 D11.4/D11.11/Notes; every live PATCH is explicit at its own cut). Supersedes: none.

## Implementation details

- **The flip-boundary deployment shape (draft).** The flip lane's handler at ADR-041c's completion boundary gains, at this ticket's dispatch, a call into this lane's creation seam (`internal/payments` or the narrowing documented at dispatch): **createEndpoint(request{mode, type='stripe', transKapath, accountScope}) → holds the whsec in the call frame → Transit-wrap → INSERT one row**; the handler's audience-bound step holds the flip's `b2.org_admin` session context; nothing of the flip's call signature changes; the grant rides the request's authorized call, never a parameter supplied by the browser.
- **Storage.** `public.webhook_endpoints` — same shared set as TKT-316i's `000058` migration; **this ticket never re-lands the table**; it only mints rows. The RLS isolation tests here pin the same matrix — tenant A ≠ tenant B, mismatched context yields zero rows.
- **Transit custody.** The whsec's wrap key is the tenant's `<slug>/integration-secrets`-class purpose key (ADR-041 D10.3 precedent — a dedicated purpose key, NOT the TRK); decrypt at use only in Core; decrypt-writes-audit ordering mirrors TKT-316i's F-12 pin verbatim (one attribution row before any ack; failure refuses).
- **No new venue step.** Migration rides TKT-316i's `000058` (`{up,down}`); this cut never lands a migration. Tests ride `CSPRNG_RLS_TEST_DATABASE_URL`'s disposable venue (pg15432/`csprngtest`).
- **Open at this cut — owed at dispatch, never invented:** exact flip-boundary call signature at the integrations handler; the wrap-key location; an ADR bump if the flip lane lacks a Transit field for the new column usage; whether the wrap rides at the ops namespace or core subprocess (candidate: same construction seam as 316i).

## Acceptance criteria

- [ ] **AC1 — creation lands atomically at the flip boundary (R2, R4, R6).** Evidence: the endpoint row exists exactly once for the flipped tenant with `we_id`/`whp_uuid` present; the whsec is Transit-wrapped; plaintext never appears in any log (grep assertion); compensating-delete fires on the injected INSERT-failure path.
- [ ] **AC2 — the ensure grant scopes hold (R1).** Evidence: grant-visible log lines carry no scope information beyond statement; the grant is created per the flip's OAuth-Standard flavor with read/write-endpoints-only scope; none of the keys mint outside this boundary (negative grep).
- [ ] **AC3 — replay safe (R3).** Re-calling the creation step for the same tenant is a no-op (returns the existing row identically); `whp_uuid` uniqueness enforced by the table constraint; no new endpoint minted for a re-flip.
- [ ] **AC4 — RLS isolation holds (R5).** Scratch pg15432 venue; tenant A cannot read tenant B's row; mismatched context reads zero rows; isolation tests run in this cut's commit.
- [ ] **AC5 — no consumer wiring exists after this cut (non-goal).** `git grep -n -E 'webhook_events|consumer' apps/core/internal/payments/webhooks.go` shows only the recording path (or matches nothing at this cut); no projection mutation ever lands here.

## Decision log

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-19 | **Cut as `TKT-316ad` — tenant-lane endpoint creation rides the flip boundary; draft; dispatch owed to user** | User ruling 2026-11-19: "begin 316i". Both pre-flight halves (architect + security, HEAD `80cc3d28`) returned REQUEST-CHANGES; the architect half's F-10 (tenant-lane endpoint registration credential unaddressed) required a decision; we take option (b): the Connect account does not exist until the ADR-041c Connect-flip ceremony mints one; endpoint creation cannot precede it — the creation rides the flip boundary, not the ingress cut. TKT-316i ships ingress only at dispatch; all endpoint creation rides this successor. | Building the ensure-grant leg into TKT-316i in the same cut (rejected — the connect-flip build lane (ADR-041c build) does not exist at HEAD; the flip is the only moment the Connect account exists; no endpoints can exist before the flip); a standalone `/v1/integrations/<slug>/register-endpoint` route (rejected — D11.8: grant is single-use, not a standing capability; there is no own-row endpoint for it without the flip's own authority); waiting for TKT-316b to mint (rejected — 316b is config-UI only, stubs everything; zero provider-write possible); pausing 316i indefinitely (rejected — ingress+migration+RLS+dedup+attribution is dispatchable now, as do-nothing-on-creation) |

## AC waivers

None.

## Verification

To be pinned at dispatch.

## Audit

To be written at dispatch.

## Files touched (TKT-316ad)

| File | Date | Commit |
| ---- | ---- | ------ |
| (draft commit — this file's cut) | 2026-11-19 | (this commit) |

## Risks / open questions

- The flip ceremony's completion-boundary call signature — pinned where the flip lane lands (this lane needs that lane's dispatch to define the seam it rides).
- The wrap-key location and the injection point into the flip handler — pinned here at dispatch with the flip lane's lane discipline.
- Venue evidence — pg15432/`csprngtest`; scratch db at dispatch.
- Whether an ADR note is owed here or at the flip lane to record the creation seam — the flip lane's dispatch will tell exactly that.
