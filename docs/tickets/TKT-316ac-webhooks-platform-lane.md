<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316ac — platform-lane Stripe webhook custody & endpoint mint (split from TKT-316i, child of TKT-316)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** project-manager (cutter) — **dispatch owed to the user; nothing below dispatches at this HEAD**
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-19); (pending) backend-dev; (pending) security; (pending) backend-testing; (pending) QA + code review; (pending) team lead (close verdict)
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)
- **Linked ADRs:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — D10.3 (platform Transit key), D10.9 (no local mint of signing material; Stripe mints), D11.1 (platform lane `POST /api/v1/webhooks/platform`; same WAF isolation, class set at the route), D11.3 (one pipeline branched by the edge-set class marker), D11.5 (platform-lane resolution: class marker only; the whsec minted by Stripe once at platform birth, "never locally minted") · [ADR-012d](../adr/ADR-012d-platform-stripe-catalog-provisioning.md) — D9 `secret/data/stripe/platform/webhook-secret` · [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) — round-5 D16
- **Linked tickets:** [TKT-316i](TKT-316i-stripe-webhooks-endpoint-lifecycle.md) — tenant lane; deferral recorded there by addition at the 2026-11-19 pre-flight fold (this ticket is the named successor both review halves demanded) · [TKT-156b](TKT-156b-stripe-adapter-live.md) — the construction seam · [TKT-316h](TKT-316h-saas-connect-subscriptions.md) — SaaS subscription lane (done)
- **Created:** 2026-11-19
- **Linked sessions:** `docs/sessions/2026-11-19.md`

## Goal

When this ticket closes, the platform-lane webhook custody is built end to end: the platform-birth Stripe webhook endpoint is minted once (manually at birth via the Stripe dashboard, or API-ensured once under a platform-restricted credential at platform establishment), its whsec is Transit-wrapped under the platform Transit key, registered in `public.webhook_endpoints` with no `tenant_id`, reachable at the gateway's `POST /api/v1/webhooks/platform` route with the edge-set `class: platform` marker (never a client input), and inbound platform-scope events verify, dedup, attribute, and persist exactly as the tenant lane does under TKT-316i — one pipeline, two class branches, never the reverse order.

## Background / context

Measured at HEAD `80cc3d28`:

- **No webhook ingress or endpoint material exists anywhere** — zero `webhook_endpoints` absent in this cut (tenant lane: TKT-316i); the platform Transit key is unref'd at HEAD (the platform ordinary account's wiring at `stripe_wiring.go` is built for SaaS-subscription use, not for an ingress; `secret/data/stripe/platform/*` is read nowhere for webhook material).
- **The platform lane is the platform's own account events**: `customer.subscription.*`, `invoice.payment_succeeded|failed` (the SaaS leg) — the same event classes the tenant lane handles, differing only in (a) the account the events arrive from, (b) the Transit key they decrypt under, (c) the attribution class they carry, (d) the absence of any tenant hint.
- **The whsec for this lane is minted by Stripe at endpoint creation ONCE — never by this platform, never re-minted** (ADR-041 D11.5). The Transit-wrap happens at that moment; the unwrap happens only in Core at verify time.
- **The platform-side route exists (route family established at TKT-316i dispatch)**: `POST /api/v1/webhooks/platform` — same WAF isolation as the tenant lane; the class marker is set by the EDGE from the route constant only (D11.3); the pipeline branches solely on that marker.

## Scope

- In scope:
  1. `public.webhook_endpoints` row shape explicitly admitting `tenant_id NULL` + `unique(mode, type) where tenant_id is null` (one platform row max); `kid` bookkeeping; `we_id`; all of it already pinned at TKT-316i's migration — this cut never re-lands them.
  2. `POST /api/v1/webhooks/platform` at the gateway (D16 shape: raw bytes forwarded unparsed; 64 KiB raw-body bound pre-parse; source-address fixed-window limiter; fail-closed on limiter error; shape+abuse control only).
  3. Platform Transit key reference at the decrypt site (`secret/data/stripe/platform/webhook-secret` — ADR-012d D9); platform-namespace Transit path per ADR-012d; decrypt at use in Core only.
  4. Platform-scope attribution row per delivery (`lane=platform`, `scope=platform`, class `operator`); audit-before-ack fail-closed ordering.
  5. RLS isolation tests proving: tenant hint on the platform lane ⇒ uniform refusal; platform context cannot see tenant rows; tenant context cannot see platform rows.
  6. `schema-erd.md` refresh unchanged from TKT-316i (shared set).
- Out of scope / non-goals:
  - **No tenant-lane work** — that is TKT-316i; owned there.
  - **No live key at any venue** — testmode/mock only until the platform-birth mint (a separate user-ruled act at production/staging, dispatch-ruled).
  - **No minting of any Stripe material locally** — D11.9 discipline verbatim.
  - **No consumer projection work** — the SaaS subscription projection rides TKT-316h's sibling successor lane; this ticket ends at verify/dedup/attribution.
  - **No wiring into ADR-011b/008a lanes**; no tenant product changes.
  - **No bypass of the 316i pre-flight block set** — this ticket does not inherit any of 316i's folds; the halves' blockers were tenant-lane-shaped by design.

## Requirements (binding implementation rules)

- **R1 — Class marker is set by the EDGE from the route constant, never from any request input.** No header, body, or query ever reroutes a delivery between tenant and platform legs; the route const pins the class. Supersedes: none.
- **R2 — No Transit decrypt outside Core.** Ops, gateway, browser, and helpers carry ciphertext only; no OpenBao policy path exists for any of them for `integration-secrets/*`. Supersedes: none.
- **R3 — Platform whsec custody: Transit-wrapped at rest, decrypted at use, never logged, never persisted below Core.** The whsec enters only at the platform-birth mint; this ticket stores it, never reads, prints, or exposes it; attribution row asserted on every delivery. Supersedes: none.
- **R4 — Isolation tests ship in the same commit as any table/grant/API.** No wrapping in an `IF`, ever; mismatch ⇒ zero rows. Supersedes: none.
- **R5 — 64 KiB raw-body bound pre-parse; source-address limiter fails closed; uniform refusal everywhere.** Pre-application failure class is one 403-shaped refusal for {malformed, unknown, oversized, bad signature, limiter error, limiter trip}. Supersedes: none.
- **R6 — No local mint of signing material.** Any `GenerateWebhookSecret()`, `whsec_` literal in code, or local mint anywhere is a blocking defect. Supersedes: none.
- **R7 — Nothing in this ticket authorizes the tenant lane.** `R7 (TKT-316i)` owns that lane; this ticket never widens `/tenant-onboard/*`, `/onboarding/*`, or the webhook path family. Supersedes: none.

## Implementation details

- **Route shape (draft at cut).** `POST /api/v1/webhooks/platform` at the gateway; thin controller; raw bytes forwarded unparsed; 64 KiB bound on raw bytes pre-parse; class marker constant `platform` set at the route constant only, never from any field — `whp_<uuid>` hints are refused unconditionally on this route (absence ⇒ refused); source-address fixed-window limiter fails closed.
- **Storage shape (shared with the 316i set).** `public.webhook_endpoints` carries `tenant_id NULL` platform rows (`unique(mode, type) where tenant_id is null`); `kid` at rest (Transit wrap-key id; bookkeeping only — never a gate, WARN on mismatch only); `we_id text unique` (the Stripe endpoint reference; persisted with the wrap at platform-birth mint); ciphertext via the platform Transit key (`secret/data/stripe/platform/webhook-secret` at prod; dev uses dev-env names); `webhook_events` same dedup key as the tenant lane, keyed on `(event_id, mode, lane='platform')`.
- **Transit.** Decrypt at use only in Core; Transit policy grants Core's identity only; no policy path exists for ops, gateway, browser, CI, or any tooling; every decrypt writes one attribution row `(lane='platform', scope='platform', integration_type='stripe', event.id)`; audit failure refuses the delivery (no ack, no dedup row) — same ordering as the tenant lane.
- **Endpoint lifecycle (platform lane).** One row max per `(mode, type)`; platform-birth mint happens only at platform establishment (manual via Stripe dashboard at birth or a single API-ensured call under a platform-restricted, single-use credential, discarded at the call); rotation is a follow-on seam — this ticket does not ship one, and all `whp_<uuid>` live-patches follow ADR-041 D11.4's PATCH-then-confirm order (`we_id` referenced).
- **What this ticket does not build.** Tenant-lane ingress; endpoint re-hint mint at runtime; the SaaS subscription consumer/projection; the connector-preferences surface; any tenant-MoR pick-up; any live key anywhere; the RLS predicate for `platform` context names beyond the platform-Transit pin — the exact platform-context string (`app.lane='platform'`-shaped) is pinned at dispatch with security in the review loop, never guessed here.
- **Open at this cut — owed at dispatch, never invented:** the exact `app.lane` context spelling for the platform RLS policy (mention shape only at this cut; pinned with security at the dispatch fold); the platform-birth mintedness verdict (dashboard vs API-ensured, and venue); the platform attribution sink's concrete carrier (`apps/core/internal/audit/platform_logger.go` class); any residency of a second platform row class; the `webhook_events.result_class/verdict` shape for `customer.subscription.*` rows (VerdictOnly reservation recorded at ADR-008a D3, one-column negative-AC-verified).

## Acceptance criteria

- [ ] **AC1 — gateway route exists and rejects all malformed deliveries byte-identically (R1, R5).** Evidence: `curl -i` captures for the seven fail classes at the testmode fixture; all bodies byte-identical; zero Transit lookups on malformed input (asserted by hook).
- [ ] **AC2 — platform-lane delivery verifies, dedups, attrites (R2, R3, R4).** Evidence: scratch-db or stripe-mock handshake; `webhook_events` row `(lane=platform, event_id, mode)`; attribution row present; second identical delivery no-op; replay race one-winner.
- [ ] **AC3 — platform context isolation proven (R4).** Scratch venue `CSPRNG_RLS_TEST_DATABASE_URL` (pg15432/csprngtest); assert: tenant context reads platform row = zero rows; platform context reads tenant rows = zero rows; absent context = zero rows.
- [ ] **AC4 — no local mint anywhere (R6).** `grep -rn -E 'whsec_|GenerateWebhookSecret' apps/ proto/` returns only obviously-test fixture values; no live-shaped literal; exit 1 for non-fixture matches.
- [ ] **AC5 — no consumer wiring anywhere (non-goal bound).** `grep -n -E 'entitlement|projection' apps/core/internal/payments/webhooks.go` matches only the recording-to-ledger path for this lane, never a subscription mutation.

## Decision log

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-19 | **Cut as `TKT-316ac` — the platform-lane custody & endpoint mint successor to TKT-316i; draft; dispatch owed** | User ruling 2026-11-19: "begin 316i". Both pre-flight halves (architect + security, HEAD `80cc3d28`) returned REQUEST-CHANGES; both required a decision on the platform-lane scope that the ticket promised but never contracted: one member of the fold (here: split, not build) — this carries the full platform-lane contract so TKT-316i can ship dispatchably; the platform birth mint cannot be verified at 15432 and needs its own venue/rule decision. | Keeping the platform lane half-specified inside TKT-316i (rejected — the halves both call it a blocking defect class; shipping an unspecified contract is not a fix); dropping the platform lane silently with no successor (rejected — the SaaS subscription lane depends on this ingress for corroborating telemetry; silence would wedge ADR-012a's divergence-alert leg); folding the platform lane completely into TKT-316i in the same commit (rejected — ~2x the gate size, different custody seam (platform Transit vs tenant/Transit), different venue evidence; same-cut is not a same-commit fix) |

## AC waivers

None.

## Verification

To be pinned at dispatch.

## Audit

To be written at dispatch.

## Files touched (TKT-316ac)

| File | Date | Commit |
| ---- | ---- | ------ |
| (draft commit — this file's cut) | 2026-11-19 | (this commit) |

## Risks / open questions

- Platform-birth mint (staging vs test) — the whsec platform row needs a Stripe-side endpoint creation act; venue undetermined at this cut; gates dispatch.
- The platform attribution sink — which durable audit carrier (platform `platform_audit_log`)? Pinned with the platform-birth mint.
- Whether the SaaS divergence-alert consumer (ADR-012a) impounds into this lane or the successor consumer lane — deferred to the consumer-cut ruling.
- The `/api/v1/webhooks/platform` surface is gateway-side only; any suggestion to put it at the ops edge is not accepted here (D11.1: same WAF isolation as the tenant lane).
