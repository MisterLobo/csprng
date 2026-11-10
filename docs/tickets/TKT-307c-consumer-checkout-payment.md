<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Consumer checkout — payment details via Stripe on `/bookings/[bookingId]/checkout`, fail-closed until TKT-156 ruling

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, booking, security
- **Status:** draft
- **Responsible agent:** frontend-dev (implementer)
- **Agents (lifecycle):** frontend-lead (QA-stage review/closer, pending); frontend-dev (implementer, pending); project-manager (author/cutter)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`
- **Linked:** parent [TKT-307](TKT-307-calendar-bookings-list.md) (`## Subticket map` — lettered children); sibling [TKT-307b](TKT-307b-web-bookings-list-wiring.md) (web list wiring, draft — the fail-closed seam pattern this ticket mirrors); [TKT-156](TKT-156-payment-live-money-movement.md) (money-movement parent, draft); [TKT-156a](TKT-156a-payment-port-devfake.md) (payment port + dev-fake, OPEN); [TKT-156b](TKT-156b-stripe-adapter-live.md) (Stripe adapter live, DRAFT); [ADR-008](../adr/ADR-008-payment-provider.md) (Stripe-only, accepted); ADR-007 §2.3 + the TKT-125 saga (PENDING → HELD → CONFIRMED); [docs/sessions/2026-11-10.md](../sessions/2026-11-10.md)

## Goal

A signed-in consumer with a PENDING booking on the `/bookings` list can advance it toward payment: a per-entry action button ("Continue to payment") opens a checkout page at `/bookings/[bookingId]/checkout` that collects payment details. Payment collection is Stripe-only (ADR-008: servers never see PANs). This ticket delivers the route, the button, the fail-closed seam, and the page states — it does NOT move money; real charging is blocked on the TKT-156 family and a ruled gateway surfacing (see Decision log).

## Background / context

Parent [TKT-307](TKT-307-calendar-bookings-list.md) (`open`, P3) built the `/bookings` list page at `apps/web/src/app/bookings/page.tsx` (landed `e1efdb2d`). Entries carry the pinned `BookingListEntry = { id, providerDisplayName, serviceLabel, slotStartUtc, slotEndUtc, status }` where `status: BookingStatus` from `apps/web/src/lib/booking/api.ts`; `statusLabel` maps CONFIRMED → Confirmed, PENDING/HELD → Pending, CANCELLED/EXPIRED → Cancelled and **throws fail-closed on any unmapped status**. The C3 `/booking` page (singular) creates and holds a booking; the list page links OUT to `/booking` for new bookings. This subticket adds the complementary **pay-to-advance** action for an existing PENDING booking — it is distinct from both the C3 creation flow and TKT-307b's list-wiring.

Verified landscape at cut (2026-11-10, do not re-derive):

- Money movement is owned by the **TKT-156 family** and is NOT built for consumers yet: TKT-156a (port + dev-fake) OPEN; TKT-156b (Stripe adapter) DRAFT; TKT-156 parent DRAFT. No gateway payment module exists (`apps/gateway/src` has booking/discovery/provider/... — no payments). No frontend payment/checkout code exists anywhere (`grep -ril checkout apps/web` → nothing). No design mock exists in `docs/design` for checkout.
- ADR-008 (accepted): Stripe ONLY; `PaymentIntent` `capture_method: manual` for deposits; refunds via the `BookingCancellationWorkflow` saga; PCI lives with Stripe.
- Saga (ADR-007 §1 + `docs/architecture/smart-booking.md`): PENDING → HELD → CONFIRMED; the deposit is captured at HELD. Payment completion drives the saga via webhook (owned by TKT-156b). **This ticket does NOT own saga transitions.**
- TKT-307b (draft) is the structural sibling and closest posture match: build the page against a fail-closed seam now, wire the real contract when it is ruled — never invent an endpoint.

## Scope

- In scope:
  - **List-side action** on `/bookings` entries (`apps/web/src/app/bookings/page.tsx`): a single button "Continue to payment" rendered ONLY for entries whose mapped status is `pending` (i.e. currently PENDING). HELD (payment already started / hold in flight), CONFIRMED, CANCELLED and EXPIRED entries → never render. An unmapped/failing status → never render (consistent with TKT-307b's fail-closed posture — zero action on unresolvable state).
  - **Checkout route**: `/bookings/[bookingId]/checkout` (plural `bookings`, sibling of `/bookings`), rendering the payment context — provider, service, slot time range — plus an **amount placeholder** pending the ruled amount/pricing source. **DO NOT invent a price.** The amount is pinned as an open question with owners backend-lead + product; render "pending ruling" when the source is unknown.
  - **Payment details collection via Stripe-Stripe ONLY**: Stripe.js / Payment Element (or Stripe-hosted Checkout Session if/when ruled — see open questions) so PANs never touch our servers, logs, DB, or any input we author. The page posts NO card fields anywhere. This is security-critical and is pinned as an explicit implementation detail with the ADR-008 citation.
  - **Seam module**: new `apps/web/src/lib/booking/checkout.ts` exporting the pinned seam (e.g. `createCheckout(bearer, bookingId)` / `confirmCheckout(...)`). Function names are pinned AFTER the gateway contract is ruled; until then the production body throws fail-closed `JourneyApiError('checkout_not_ruled', …)` mirroring TKT-307b's `bookings_list_not_ruled` pattern, with a fake adapter behind the same seam for jest. **NO invented endpoint may be committed.**
  - **Two running modes**: a fake adapter for the jest suite + a real fetch for prod, behind the same seam — never an env/`if` branch in page logic.
  - **Page states pinned** (loading / error / empty / ready — see Implementation details); the button is reachable by keyboard with an accessible name.
  - **Tests**: spec `apps/web/src/app/bookings/[bookingId]/checkout/page.spec.tsx` (co-located under the route) asserting, mechanically: button renders iff status pending; clicking navigates to the checkout route with the booking id; the checkout page renders the Stripe-element seam hook point; a fail-closed adapter rejection renders the honest error state; an unmapped status renders no button.
- Out of scope / non-goals:
  - **Money movement**: creating/capturing PaymentIntents, Stripe keys/config, webhooks, idempotency, and saga transitions (PENDING → HELD → CONFIRMED) — owned by TKT-156a / TKT-156b / TKT-156c / TKT-156 parent. This ticket carries NO Stripe secrets and NO money-handling code, and does NOT mutate booking status from the page.
  - **Pricing/amount ruling** (who quotes the deposit; where the amount comes from) — named as an open question, owners product + backend-lead. This ticket MUST NOT invent a number.
  - Provider-side checkout or payout flows.
  - A new provider ADR; the Stripe-only ruling is ADR-008, consumed as-is.
  - Changing the C3 `/booking` page, or the list page's adapter contract from TKT-307b, or the `BookingListEntry` shape from TKT-307.

**Boundary (interface consumed):** the interfaces this ticket touches and who owns what:

| Surface / interface | Owner | This ticket's half |
| --- | --- | --- |
| `GET /v1/bookings` list contract + `BookingListEntry` shape | [TKT-307a](TKT-307a-consumer-bookings-list-rpc.md) + [TKT-307](TKT-307-calendar-bookings-list.md) | Consumes entries; adds the pending-only button. Never amends the shape. |
| Web list adapter (`listBookings`) | [TKT-307b](TKT-307b-web-bookings-list-wiring.md) | Consumes it as-is from page logic; never edits `list-bookings.ts`. |
| Payment port + dev-fake; Stripe adapter; gateway surfacing (create/confirm payment-intent routes) | [TKT-156a](TKT-156a-payment-port-devfake.md) / [TKT-156b](TKT-156b-stripe-adapter-live.md) / TKT-156 parent; gateway route ruling = backend-lead | Wires the seam only after the contract is ruled; until then the seam body throws `checkout_not_ruled` (fail-closed). |
| Saga transitions (PENDING → HELD → CONFIRMED), webhook-driven | TKT-156b (webhook) + the TKT-125 saga machinery | Does not touch; the page never PATCHes booking status. |
| Amount / pricing source (deposit quote) | Unruled — product + backend-lead (TKT-156 family) | Renders "pending ruling"; invents no number. |

## Implementation details

- **Route pin:** `apps/web/src/app/bookings/[bookingId]/checkout/page.tsx`. Plural `bookings`; a dynamic segment `[bookingId]` (string, taken from the route param, never from a query string). The singular `/booking` remains C3 and is untouched.
- **Button pin (list page):** label exactly `Continue to payment`; rendered per entry iff the entry's mapped status is `pending` (PENDING only — HELD means payment already in flight, so no second action). `<button type="button">` (or a `Link` to `/bookings/<id>/checkout` if navigation-only is ruled at implementation; the spec then asserts the href), focusable by keyboard (native element, no `tabIndex={-1}`), with an accessible name equal to `Continue to payment` (visible text suffices — no `aria-label` override that drifts). CONFIRMED / CANCELLED / EXPIRED / HELD / unmapped → never rendered.
- **Seam module pin:** new `apps/web/src/lib/booking/checkout.ts`, sibling of `list-bookings.ts`. Exported names are pinned AFTER the gateway contract is ruled (suggested: `createCheckout(bearer: string | null, bookingId: string): Promise<CheckoutSession>` and `confirmCheckout(...)`); until then, only the module skeleton + the fail-closed production body may exist. Production body throws `JourneyApiError('checkout_not_ruled', 'Checkout is not available yet.', 501)` — mirroring TKT-307b's `bookings_list_not_ruled`. A fake adapter behind the same seam serves jest. **No invented URL, route, or request shape may be committed before the ruling.** Two modes only (fake for jest, real fetch for prod); never an `if (process.env…)` branch in page logic.
- **Page states (pinned):** `loading` (`role="status"`, skeleton/spinner — shown while the seam call is in flight), `error` (`role="alert"` + Retry — shown when the seam rejects, including `checkout_not_ruled`; the message is honest and generic to the consumer, e.g. "Checkout is not available yet.", never a stack or Stripe internals), `empty` (shown when the booking id resolves to nothing the page may act on — e.g. booking not found / fetched entry absent; distinct from loading and error), `ready` (the payment form region + the payment context block). No silent blank render in any state.
- **Stripe-only card collection (security pin, ADR-008):** card details are collected exclusively inside Stripe-hosted iframes/Nodes injected by Stripe.js — **Payment Element** (preferred) or a Stripe-hosted **Checkout Session** redirect/embedded surface if/when ruled. Our code MUST NOT author `<input>` elements for card number / expiry / CVC, must never read, log, transmit, or persist any PAN/CVC/expiry value, and must never see `PaymentMethod`/`PaymentIntent` secrets beyond what Stripe.js returns as opaque tokens/ids. Cite ADR-008 (accepted) in the code comment at the seam and in the page. No Stripe **secret** key (`sk_*`, `rk_*`) anywhere in the web bundle, env files committed to the repo, or logs — Stripe publishable key (`pk_*`) only, injected as a client-safe public env var when the contract is ruled. PCI scope stays with Stripe entirely.
- **Amount (pinned, unruled source):** the page renders the amount region as "Amount: pending ruling" (or equivalent honest copy) when no ruled source is available — never a placeholder dollar figure, never `0.00` presented as a quote. The amount appears only after the product + backend-lead ruling names its source (see Decision log + Risks).
- **Payment context block (pinned, read-only):** provider display name, service label, slot start–end in consumer-local time — read from the fetched/passed booking context (the page reuses the same entry shape already rendered by the list; no second list endpoint is invented). Read-only: no editing of slot, provider, or service on this page.
- **Spec files (pinned paths):** `apps/web/src/app/bookings/[bookingId]/checkout/page.spec.tsx` (the co-located route spec) + reuse/extend `apps/web/src/app/bookings/page.spec.tsx` only for the button visibility assertions (list-page half). Fake adapter stubbed at the seam (`checkout.ts`) — never at `fetch` for page-state tests; mapping/fetch tests (when the real body lands post-ruling) mock `global.fetch`, mirroring TKT-307b's `list-bookings.spec.ts` pattern.
- **Keyboard & a11y:** the action is a native button/link; the checkout page's primary action ("Pay …" / "Continue") is likewise a native control with an accessible name; focus order follows DOM order; error state uses `role="alert"`.
- **No secrets:** no `sk_*` / `rk_*` / webhook signing secret anywhere in this ticket's diff; the webhook-signing path is TKT-156b's.

## Plan

1. Cut (this pass, project-manager): ticket + index row + parent map row + session section; gates; commit. No code in this cut. The ticket stays `draft` until the promotion pre-flight loop (TKT-258) runs it — do not promote here.
2. Promotion pre-flight (post-cut, NOT this pass): the two read-only lanes execute every AC pass bar; fix → re-review until ACCEPT, max 10 passes; `B−` floor on the review of implementation details + scope boundaries.
3. frontend-dev dispatch (only after promotion ACCEPT): implement per Implementation details against the fail-closed seam (fake adapter + jest), leave the production body throwing `checkout_not_ruled`.
4. Blocked wiring (only after TKT-156a OPEN work lands AND TKT-156b is ruled/landed AND the gateway surfacing is ruled): swap the fail-closed body for the real fetch per the ruled contract, in a superseding decision-row change — never by drifting this ticket's pins silently. The amount placeholder resolves in the same pass as the product + backend-lead ruling.
5. QA gate (owner: testing + QA agents + team lead): run the scoped suite (`npx jest "src/app/bookings/[bookingId]/checkout/page.spec.tsx" src/app/bookings/page.spec.tsx --silent` from `apps/web`), static analysis (`npx tsc --noEmit -p tsconfig.json` from `apps/web`, `npx eslint` on touched web paths), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-11-10 | Cut as TKT-307c, a lettered child of TKT-307; `TKT-307a` verified `done`, `TKT-307b` verified `draft`, `TKT-307c` verified free at cut (`ls docs/tickets/TKT-307*` shows only parent + a + b; `gate-ticket-uniqueness.mjs` run at cut) | Lettered children are the binding form for children of a parent (TEMPLATE.md TICKET STRUCTURE); 307a owns the backend RPC, 307b owns the web list wiring, so the pay-to-advance action takes the next free letter — encoding order under one parent and one subticket map. | A new numbered ticket (rejected: breaks the parent grouping and the parent's subticket map). Folding the checkout into TKT-307b (rejected: 307b is list-wiring only; checkout is a new surface, a new route, and a security-critical flow — a second close bar). Folding into TKT-156 (rejected: TKT-156 owns money movement; this is a consumer UI surface blocked on it — different lane, different bar). |
| 2026-11-10 | Stripe-only collection is a pinned security detail, not an implementation choice: Payment Element (or ruled Checkout Session) is the only card-collection surface; the page authors zero card inputs; no PAN/CVC/expiry is ever read, logged, transmitted, or persisted by our code | ADR-008 (accepted) rules Stripe as the sole payment provider precisely so PCI scope and card-data handling live with Stripe; a single authored `<input name="card">` would pull the whole app+infra into PCI DSS scope and violate the accepted ADR. The pin also keeps the jest suite honest — a spec asserting "no card fields exist in our DOM" is mechanically checkable. | Stripe Checkout via raw redirect with our own pre-form (rejected: still authors form machinery we do not need). A generic `<PaymentForm>` abstraction over providers (rejected: ADR-008 is Stripe-only by acceptance; an abstraction invents a second provider path ADR-008 forbids). Collecting card data via our own form + tokens-before-submit (rejected: direct ADR-008 violation). |
| 2026-11-10 | Fail-closed seam pre-ruling posture: until the gateway surfacing (create/confirm payment-intent routes) is ruled and TKT-156a/156b land, the production body of `apps/web/src/lib/booking/checkout.ts` throws `JourneyApiError('checkout_not_ruled', …)`; jest runs against a fake adapter behind the same seam; no invented endpoint is committed | The TKT-051b / TKT-307b failure mode is coding against a fictional contract; the honest state is a buildable page whose production path refuses honestly. The promotion loop executes ACs against the tree, so the seam must exist in a green, fail-closed form before dispatch; an invented URL would drift from whatever the TKT-156 family rules (path, authz, idempotency, envelope). | A guessed `POST /api/v1/bookings/:id/payment-intent` (rejected: unruled; guaranteed drift; commits a fiction). Leaving the page unbuilt until 156b lands (rejected: the button + route + states + fake-adapter tests are landable now; only the wiring is blocked, and the block is explicit). An env flag enabling a real fetch early (rejected: an env/`if` branch in page logic violates the two-mode rule). |
| 2026-11-10 | No price is invented anywhere in this ticket: the amount renders as "pending ruling" until product + backend-lead rule the deposit source (inside the TKT-156 family); the page must not display a number, a `0.00`, or a guessed fee | An invented amount on a payment surface is a false quote to a consumer — materially worse than an honest "pending ruling"; the manual-capture deposit amount under ADR-008 is a product + backend contract decision (who quotes, when, in which currency, from which source of truth), and the TKT-156 family is where that ruling lives. Recording the unknown as an open question with named owners keeps it from being silently decided by the implementer. | A hardcoded demo amount (rejected: consumers would see a fabricated quote; also would hardcode a number into ACs/tests). Deriving the amount from service/pricing data visible in the tree today (rejected: no consumer-facing pricing source is ruled; deriving invents the ruling). Leaving the amount region off the page entirely (rejected: the layout must reserve the slot so the ruling lands as a data change, not a redesign). |
| 2026-11-10 | This ticket does NOT own or perform saga transitions (PENDING → HELD → CONFIRMED) and never PATCHes booking status; payment completion reaches the saga via the TKT-156b webhook, and the page only renders states | ADR-007 §1 / docs/architecture/smart-booking.md pin the saga as the state authority, and the TKT-125 saga rules transitions as server-side, event-driven steps (deposit captured at HELD). A page that "confirms" a booking from the browser would create a second, client-side transition path — racing the webhook, bypassing idempotency, and duplicating transition logic. The page may only initiate the payment step and render what the read surface reports. | Confirming the booking optimistically client-side on Stripe success (rejected: splits the saga's authority; the webhook is the transition owner). Polling for status post-payment inside this ticket (rejected: read-surface wiring belongs to the ruled contract; if polling is ruled, it rides the same seam — noted in open questions, not pinned half). Blocking the ticket on saga completion (rejected: this ticket closes on route + button + seam + states; saga is 156's close bar). |
| 2026-11-10 | Real charging is BLOCKED on TKT-156a (port + dev-fake, OPEN) AND TKT-156b (Stripe adapter, DRAFT) landing AND a ruled gateway surfacing (create/confirm payment-intent routes); the fail-closed seam is the committed state until all three clear | A web ticket cannot ship real charging before the port, the Stripe adapter, and the gateway contract exist — any of the three missing is sufficient for the seam to stay closed. Recording the block as a decision row (with the unblock condition) makes the dependency auditable and stops a future lane from "just wiring it up" against a half-landed backend. | Treating TKT-156b's DRAFT as sufficient (rejected: draft carries no landed contract; the gateway surfacing may not even be specced yet). Optionality via feature flag (rejected: flags hide the block instead of recording it, and the two-mode rule forbids the page-logic branch). |
| 2026-11-10 | HELD entries never render the button | HELD means a hold is in flight / payment already initiated (deposit capture at HELD per the saga); offering "Continue to payment" there would double-fire payment initiation against the TKT-156 idempotency story. PENDING-only is the narrowest honest rule and matches the goal verbatim. | Rendering for PENDING and HELD with different copy (rejected: two payment-start surfaces, one owner needed — defer to product if HELD-resume is wanted). Rendering for every non-cancelled entry (rejected: CONFIRMED needs no payment; the button would lie). |
| 2026-11-10 | Session file committed with only this lane's section staged (via a filtered `git apply --cached --recount` patch); the foreign 2026-11-10T21:37:27 Supervisor diagnosis section stays uncommitted in the working tree | The shared session file `docs/sessions/2026-11-10.md` carries another lane's uncommitted diagnosis section contiguous with this lane's appended section in the same hunk, so `git add -- docs/sessions/2026-11-10.md` would sweep foreign scope into this cut's commit (forbidden — never another lane's paths). Path-leak on the staged set passed (0 violations); the hold is foreign-content exclusion, not a gate failure. The foreign section remains in the working tree for its owner to commit. | Staging the whole session file (rejected: sweeps another lane's uncommitted section into a `Refs: TKT-307c` commit — same class of violation as `git add -A`). Holding the session file out of the commit entirely (rejected: my section passes every gate; excluding it would drop the required session evidence). Amending/reordering to make the sections separable (rejected: session-log immutability). |

## Acceptance criteria

- [ ] AC1 — `node scripts/gate-ticket-uniqueness.mjs` exits 0 with `VERDICT: PASS` (numeric ID 307 maps to exactly one non-lettered file; lettered children excluded by design).
- [ ] AC2 — `test -f apps/web/src/app/bookings/[bookingId]/checkout/page.tsx` exits 0 (checkout route page exists at the pinned path).
- [ ] AC3 — `test -f apps/web/src/app/bookings/[bookingId]/checkout/page.spec.tsx` exits 0 (co-located spec exists at the pinned path).
- [ ] AC4 — `test -f apps/web/src/lib/booking/checkout.ts` exits 0 (seam module exists at the pinned path).
- [ ] AC5 — `grep -c 'checkout_not_ruled' apps/web/src/lib/booking/checkout.ts` returns ≥ 1 (fail-closed pre-ruling body present with the pinned token).
- [ ] AC6 — `grep -c 'Continue to payment' apps/web/src/app/bookings/page.tsx` returns ≥ 1 (the button label is pinned in the list page).
- [ ] AC7 — `grep -cE 'sk_live|sk_test|rk_live|rk_test|whsec_' apps/web/src/app/bookings/\[bookingId\]/checkout/page.tsx apps/web/src/lib/booking/checkout.ts` returns 0 (no Stripe secret or webhook key in the diff — ADR-008 pin).
- [ ] AC8 — `grep -ciE 'card.?number|cardholder|ccv|cvc' apps/web/src/app/bookings/[bookingId]/checkout/page.tsx` returns 0 (no card inputs authored by us — Payment Element is the only collection surface).
- [ ] AC9 — `cd apps/web && npx jest "src/app/bookings/[bookingId]/checkout/page.spec.tsx" --silent` exits 0 with `Tests:` passed and 0 failed (button renders iff status pending incl. unmapped → no button; click navigates to `/bookings/<id>/checkout`; page renders the Stripe-element seam hook point; fail-closed rejection renders `role="alert"`).
- [ ] AC10 — `cd apps/web && npx jest src/app/bookings/page.spec.tsx --silent` exits 0 (list-page half: button visibility assertions pass alongside the existing suite).
- [ ] AC11 — `cd apps/web && npx tsc --noEmit -p tsconfig.json` exits 0 with no output.
- [ ] AC12 — `cd apps/web && npx eslint src/app/bookings/page.tsx "src/app/bookings/[bookingId]/checkout/page.tsx" "src/app/bookings/[bookingId]/checkout/page.spec.tsx" src/lib/booking/checkout.ts` exits 0 with no output.
- [ ] AC13 — `grep -c 'role="status"' "apps/web/src/app/bookings/[bookingId]/checkout/page.tsx"` returns ≥ 1 (loading state present).
- [ ] AC14 — `grep -c 'role="alert"' "apps/web/src/app/bookings/[bookingId]/checkout/page.tsx"` returns ≥ 1 (honest error state present).
- [ ] AC15 — `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `REGRESSION=0` against the committed tree (index row present, decision-log table continuous, status `draft` in vocabulary).
- [ ] AC16 — **BLOCKED (until TKT-156a lands and the gateway surfacing is ruled)** — bar, to be executed at ruling time: `grep -cE 'checkout_not_ruled' apps/web/src/lib/booking/checkout.ts` returns **0** (fail-closed body replaced by the ruled real fetch, verified when TKT-156a/156b wiring is unblocked). Until then this box stays unticked and the inverse (AC5 ≥ 1) is the committed truth.
- [ ] AC17 — **BLOCKED (until the amount/pricing source is ruled by product + backend-lead)** — bar, to be executed at ruling time: `grep -c 'pending ruling' "apps/web/src/app/bookings/[bookingId]/checkout/page.tsx"` returns **0** (placeholder replaced by the ruled amount rendering). Do NOT tick before the ruling lands.

## AC waivers

None (draft; boxes unticked by policy — closing lane ticks on evidence).

## Verification

Commands run and their evidence (cut-time gates; implementer pastes build evidence here at close):

```
node scripts/gate-doc-integrity.mjs --quiet → exit 0, REGRESSION=0 (at cut time)
node scripts/gate-ticket-uniqueness.mjs   → exit 0, PASS (at cut time)
node scripts/gate-ticket-scope-clarity.mjs → exit 0 (at cut time, if wired)
node scripts/gate-session-stamp-order.mjs  → exit 0, PASS (at cut time, pre-append)
node scripts/gate-session-stamp-future.mjs → exit 0, AHEAD=0 (at cut time, pre-append)
node scripts/gate-session-filename.mjs     → exit 0 (at cut time)
```

Migration policy: read and confirmed not engaged — web-only surface (route, button, seam, page), no schema/model/migration change (`docs/architecture/migration-policy.md` §0 out of scope).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| --- | --- | ------------- | ------------- |
| 2026-11-10 | project-manager | Cut: uniqueness + scope-clarity + doc-integrity + stamp gates (draft, no code) | PASS — see Verification block; no code-review grade claimed; ticket stays `draft` pending the promotion pre-flight loop. |

## Files touched (TKT-307c)

| File | Change | Commit |
| --- | ------ | ------ |
| `docs/tickets/TKT-307c-consumer-checkout-payment.md` | New draft ticket (this file): consumer checkout — Stripe-only payment-details collection, fail-closed seam, mechanical ACs | `Refs: TKT-307c` (cut commit) |
| `docs/tickets/README.md` | Index mirror row for TKT-307c (draft, P3) | `Refs: TKT-307c` (cut commit) |
| `docs/tickets/TKT-307-calendar-bookings-list.md` | Parent subticket map: one additive row for TKT-307c (existing rows untouched) | `Refs: TKT-307c` (cut commit) |
| `docs/sessions/2026-11-10.md` | Session-log section for this cut (held out of the commit if the path-leak gate fails on a foreign line; see session note) | `Refs: TKT-307c` (cut commit) |

## Risks / open questions

- **Pricing/amount source — OPEN, owners product + backend-lead.** Who quotes the deposit, from what source of truth, in which currency and minor units, and when (at create-intent time vs. at confirm) is unruled. Until ruled, the page renders "pending ruling" and AC17 stays unticked. Any implementation that invents a number violates this ticket's pin and criterion F.
- **Gateway surfacing shape — OPEN, owner backend-lead (TKT-156 family).** The create/confirm payment-intent routes (paths, authz, idempotency keys, envelope) do not exist yet. The seam's exported names and the real fetch body are pinned only after that ruling; pre-ruling, `checkout.ts` stays fail-closed with `checkout_not_ruled`.
- **Checkout Session vs Payment Element — OPEN, owner frontend-lead + product (after TKT-156b lands).** ADR-008 permits either Stripe surface; the pin prefers Payment Element (embedded, fewer redirects) but defers the final form to the ruled contract. Switching surfaces does not change the seam boundary or the no-card-fields pin.
- **HELD-resume UX — OPEN, owner product.** If product wants an interrupted-payment resume button on HELD entries (re-enter checkout rather than start over), that is a distinct pin and its own decision row, not smuggled into the PENDING-only rule.
- **Checkout-from-list navigation contract — OPEN, owner frontend-lead.** Whether the button is a `Link` (navigation-only, easier e2e) or a `<button>` + router push (easier analytics hooking) is an implementer-visible detail; pin at implementation with a decision row if it deviates from the Implementation details above.
- **Polling vs webhook-driven status refresh after payment — OPEN, owner backend-lead.** The page must not poll uncached endpoints; whether a `revalidate`/refetch rule is needed for the list after checkout completes rides the ruled contract, not this cut.
- **Blocked-on summary (decision rows above):** real charging is blocked on TKT-156a OPEN work landing + TKT-156b ruled/landed + the gateway surfacing ruling. Until all three clear, the committed state of this ticket is the fail-closed seam and the honest error state.
