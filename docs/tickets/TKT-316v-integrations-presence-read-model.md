<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316v — Integrations presence read-model: journey wizard knows done vs new per integration (child of TKT-316; sibling of TKT-316r and TKT-316q)

- **Type:** feature
- **Priority:** P2
- **Tags:** frontend, backend
- **Status:** draft
- **Responsible agent:** frontend-dev (client read) + backend-dev (ops-edge presence endpoint); ui-ux-design owns the done-state rendering; frontend-lead QA
- **Agents (lifecycle):** architect (author/cutter, 2026-11-17); ui-ux-design (rendering ruling at dispatch — chip/badge/banner/disabled-state class, wording, a11y); frontend-dev (client fetch + journey-store slice); backend-dev (ops-edge presence endpoint against same assertion-gate discipline); frontend-lead (frontend QA); backend-lead (seam review); devops-qa (final gate)
- **Created:** 2026-11-17
- **Created at HEAD:** `6b2fcd56ebbd9e3f855d5c1a69cf3481498fecde`
- **Linked ADRs:** [ADR-041f](../adr/ADR-041f-tenant-authored-market-catalogue.md) — accepted; [ADR-041d-universal-journey-state-streaming](../adr/ADR-041d-universal-journey-state-streaming.md) — universal journey-state read vocabulary (reference, never an edit)
- **Depends on:** TKT-316r (`draft`) — the wrap ceremony whose at-rest cells would carry a presence signal (never a value-bearing read) if ruled at dispatch; TKT-316q (`done`) — the wizard page whose CTA renders on the done-state class
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)

> **Priority justification (P2).** Without this the journey wizard is permanently blind to whether the tenant wired an integration earlier — every mount shows "new", a tenant repeatedly clicking through an already-wired Stripe reveal gets the wrong next step, and the live-proof/booking path has no evidence-of-wrap hook for the run-book's checklist assertions. P1 excluded: no security effect, purely UX/state-read correctness. Stands above P3 because it owns the product-honest answer to "is this tenant wired yet", which the user pinned explicitly.

## Goal

Make each integration's presence — **wired-previously vs never-wired-not-yet** — a first-class, queryable, renderable fact at the page level for the Stripe market-catalogue integration, refactored into a shape any sibling integration can reuse, so the journey wizard and downstream family pages stop pretending the answer is binary-unknown to the tenant.

## Scope

In scope — exactly these paths:

1. **Ops-edge presence endpoint** — a new sibling route in the sibling endpoint family (the same `AddCatalogAdmin`-class registration per TKT-316q's landed pattern — never an extension of `CatalogAdminEndpoints.cs` itself):
   `GET /v1/tenants/{slug}/integrations/stripe/presence` → HTTP 200 `{present: boolean}` whenever an at-rest at-yet-unminted wrap cell can be observed; 404 (identical denial discipline as the family) when never-present; never echoes ids, values, or anything about the existing cell
   - `x-tenant-assertion` discipline byte-identical to the save endpoint (same middleware, same scope gate)
   - never a different status class — 200-with-boolean or the ONE generic denial; anything else fails at the dispatcher
   - presence derived from the same `market_wrapped_api_key` carrier grep as the wrap ceremony, read-only
   - **no database row creation, no schema changes if derivable from the cells' existence; the dispatch rules on this point explicitly, never a drive-by migration**
2. **Client hydrate (`apps/admin`)** — at mount of `apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx` (the inert stub at HEAD) and at mount of `apps/admin/src/app/tenant-onboard/market-catalog/page.tsx`:
   - single fetch to the presence endpoint; result stored in a journey-store slice for the market stripe wiring (`stripeMarketWrap: 'done' | 'new' | 'unknown'`); unknown on network error/404
   - renders band: **`new`** — the page renders the paste surface (post-wrap protocol) per TKT-316r; **`done`** — the page renders the wired state (badge/banner; replaces the paste surface OR offers a `Replace key?` mask-then-confirm affordance; never a drop of the existing wrap); **`unknown`** — fail-closed rendering matching the current HEAD as if not wired, with an honest error line, never a silent pass.
3. **Journey-store slice** — a new read-only `stripeMarketWrap` section on `useJourneyStore`, hydrated once per mount, never written from the client.
4. **Wire into the wizard page** — the catalogue Save (`/tenant-onboard/market-catalog`) mounts the same presence fetch to render a small tertiary indicator (`done` → green check badge beside the Save CTA; `new` → hint line pointing the operator to the integrations page; `unknown` → neutral).
   - indicator mutates nothing else; the Save still fires identically (no behaviour coupling); pure presentation.
5. **Spec + e2e fixture discipline** — presence-flag flip tested with fake adapter in both pinned venues (jest-flavoured + any integration fixture pinned at dispatch); nothing hits the live Stripe path; no live tenant touched by tests.
6. **Session record** at close per discipline.

Out of scope / non-goals: any wrap ceremony changes of any kind (TKT-316r's bytes are untouched); any presence for non-Stripe integrations (the shape is reusable but the cut ships Stripe only); any schema of the at-rest cells; any migration additions absent a dispatch ruling; any attestation admission gates for other flows; any Telemetry/vs-Journey gating flip-masking for other lanes; any ADR edits of any kind.

## Acceptance criteria

- [ ] **AC1 — presence=true pre-absent.** At initial load with zero wraps in any row, the page renders the not-wired state; `unknown` is indistinguishable from "not yet wired" for the operator.
- [ ] **AC2 — presence flips post-wrap.** After first wrap (per-venue), mounting the page renders the wired state without requiring a manual refresh/reload; render flip matches the flag byte-exactly; flip is one-way this session.
- [ ] **AC3 — presence=true persistent.** An intent previously wrapped (pre-existing stripe cell in pg) renders wired at first mount; nothing mounts stale.
- [ ] **AC4 — unknown fail-closed.** fetch error/timeout/404 renders the same neutral state a fresh tenant sees; never claims wrapped, never asserts unwrapped; operator hint line does not leak infra details.
- [ ] **AC5 — no byte signal.** The 200 response carries `{present:boolean}` absolutely zero bytes of any key material; the client stores only the enum; the journey store slice is enumerable-shaped (no at-rest cells, no kid, no wrap marker).
- [ ] **AC6 — byte-exact re-render.** Identical server state ⇒ identical UI; no incidental randomness; mounts cycle cleanly (AC2/3 with remount).
- [ ] **AC7 — no live network.** All test paths use fakes; `go test` green on 15432; zero Stripe calls in the suite.
- [ ] **AC8 — no drive-by.** Diff over this ticket's cited paths only; no edits to 316q, 316r, 316n, TKT-316t, TKT-316u; nothing in apps/web; no ADR touched.

## Risks / open questions

- Seed vs runtime: the presence signal reads an at-rest cell that only exists once the wrap ledger/lane lands (316r first). Cutting this before 316r closes leaves `stripeMarketWrap: 'unknown' ∈ forever-during-cut` — honest as written; the slice grows a real signal only after 316r proves under the run-book live proof.
- Journey-state-per-session: the page semantics stay mount-local; storing the flag in the store is convenience, nothing depends on it.
- Presence comes from one logical condition — the cell's existence AND absence of a retract flag if ruled at dispatch. If no retract flag, `skip`-the-step flip is impossible by ruling — that's the shape vs sibling-read split; a retract gate is a separate ticket (TKT-316w or sibling).
- Session-cookie vs T-implied role semantics — same neutral gate applies as the rest of the AdminEdge family, no new role sentencee.

## Implementation details

Cut at dispatch; not implemented at cut time.

## Verification

- `npx tsc --noEmit` — exit 0 (tree-level at close)
- `cd apps/admin && npx jest` — exit 0 (at close)
- Venue 15432 : presence-flip test green (scripted, fake Transit or session-only fixture per rollout ruling)

## Audit

| Date | Owner | Gate | Result + refs |
| ---- | ----- | ---- | ------------- |
| (pending) | (pending) | Pre-flight loop (two read-only halves) + dispatch ruling (user) | owed at dispatch |

## Decision log

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-17 | **Cut — sibling to TKT-316r per user ruling (in-session, '(b)': the journey wizard must learn whether an integration was previously done or is new; user ruled against folding the read-model into 316r)** | TKT-316r pinned a write-only wire (browser-encrypt + opaque store) with no read surface; the wizard is permanently blind to past wraps; the user ruled (in-session 2026-11-17, verbatim option (b)) that the read-model lives as a sibling, not a fold. Architect cuts this ticket as the carrier. Presence returns a boolean only, never bytes; rendering at the wizard level is ui-ux-design's dispatched ruling, not this ticket's pinned default. | Folding into TKT-316r (rejected — '(b)'); doing nothing and accepting blind wizard (rejected — user made the need explicit); embedding presence as an at-rest bit on the tenant's own identity row (rejected — tenant-of-tenant state mutation; out-of-family); meta-refresh polling (rejected — no-poll precedent at HEAD); reusing the journey-store stripeMarketWired field without server truth (rejected — the store cannot lie; it reads from one truth, not two). |
