<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant-admin onboard — Slice B integrations build (index/Stripe/Calendar/generic, config UI only)

- **Type:** feature
- **Priority:** P4
- **Tags:** frontend, security
- **Status:** open
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) frontend-dev (implementer); (pending) frontend-testing (testing); (pending) frontend-qa (QA); (pending) frontend-lead (closer)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

Configuration-only UI for the four integrations pages (index, Stripe, Calendar, generic) exists in `apps/admin` on the tenant origin: secrets are masked, no plaintext secret is stored or transmitted, webhook URLs are displayed, and every backend interaction is explicitly stubbed — there is no integration backend wiring in this slice.

## Background / context

- Parent: [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) (family governor; this ticket is build Slice B, a child of TKT-316). Mockup slice source: [TKT-312](TKT-312-tenant-admin-integrations-mockups.md) (design-only) and the spec's Integrations extension in [tenant-admin-onboard-spec.md](../design/tenant-admin-onboard/tenant-admin-onboard-spec.md).
- Corpus facts the design rests on (spec, with sources): Stripe is the only adopted payment provider (ADR-008); deposit = manual-capture PaymentIntent; live keys rotate into the platform secret store at cutover under TKT-156c ownership. No ops API for integration configuration exists in the frozen tenant-journey client (`apps/admin/src/lib/tenant-journey/api.ts`) — verified at cut time: the client exposes tenant/invitation/status endpoints only.
- Perimeter: same as Slice A — `b2.org_admin`, tenant session, tenant origin, under the `/tenant-onboard` gate (Slice A, TKT-316a, owns the gate; this slice's routes live beneath it). Secrets masked, never plaintext (mockup rule, inherited).

## Scope

- In scope:
  - Four routes under `apps/admin/src/app/tenant-onboard/integrations/`: index (`page.tsx`), `stripe`, `calendar`, `generic` (each `page.tsx`), following the Slice A page conventions and `wizard-ui` classes.
  - Masked-secret inputs (password fields, reveal-on-explicit-action only), webhook URL display, connect/disconnect and test-webhook buttons rendered in their stubbed state.
- Out of scope / non-goals:
  - Any backend wiring: no fetch to ops/core, no new endpoint, no secret persistence (no localStorage/sessionStorage/cookie write of any secret value), no Stripe/Calendar provider SDK, no OAuth flow.
  - Live Stripe mode selection and any real provider selection for the generic slot (TKT-156c / future provider ticket, per spec).
  - Calendar sync execution and availability logic (display of settings only).

### Per-interface boundary table

| Interface | This slice's half | Owner of the other half |
| --------- | ----------------- | ----------------------- |
| Tenant session gate (`/tenant-onboard`) | Pages render beneath the gate; no gate logic owned here | TKT-316a (Slice A) owns `middleware.ts` and the prefix |
| Frozen tenant-journey client | Not used: no tenant field is read or written by integrations pages (timezone for Calendar comes from Slice A's settings page, not refetched here) | TKT-277d contract (frozen) |
| Stripe backend (accounts, keys, webhooks, capture, payouts) | Config UI only: masked fields, mode display (test pre-configured), webhook URL display, stubbed buttons | Stripe adapter/cutover tickets TKT-156b/TKT-156c; ops payment endpoints (future) |
| Calendar backend (sync, visibility) | Config UI only: Add-to-Calendar toggles, sync/visibility/timezone display, all stubbed | Calendar/bookings backend (TKT-307 family); sync engine ticket (future) |
| Secret storage | None in this slice: values live only in component state for the session, never persisted or sent | Platform secret store (OpenBao Transit), TKT-156c cutover |
| Webhook URL | Displayed string derived from `opsBase()` (`NEXT_PUBLIC_OPS_URL`) + `/v1/...` path pattern, marked as display-only | Ops webhook ingress (TKT-156b, verify-first + `event.id` dedup) |

## Implementation details

- Routes: `apps/admin/src/app/tenant-onboard/integrations/page.tsx` (index cards with connected/not-connected status, all statuses from static mock state labeled stub), `.../stripe/page.tsx`, `.../calendar/page.tsx`, `.../generic/page.tsx`. Client components, no data fetching anywhere in the slice (`fetch(` count in added files = 0).
- Stripe page fields (from mockup): mode display (test, pre-configured, not editable), masked connected account, masked publishable/secret keys (`type="password"`, `autoComplete="off"`, reveal toggle that only flips input type and never logs), webhook endpoint URL (read-only text from `opsBase()` + `/v1/stripe/webhook`, labeled display-only), masked signing secret, deposit/capture (manual-capture note), payout/settlement selects, connect/disconnect + test-webhook buttons (disabled or click → stub notice; no network call).
- Calendar page fields: Google/Apple/Outlook Add-to-Calendar toggles (component state), availability sync selects, public-slots-only visibility display, timezone display (read-only text "from Settings", no refetch).
- Generic page: pattern examples only (email/SMTP, analytics), every undecided item carries a visible `VERIFY` marker; no provider is selected, no fields beyond the pattern shown.
- Secret hygiene (committed, not aspirational): no `localStorage`/`sessionStorage`/`document.cookie` write in any added file; no secret value in any URL, log, or error string; inputs cleared on unmount not required but values never leave component state. Stub notice: every action button's handler shows an inline "Not connected — backend wiring is out of scope for this slice (TKT-316b)" message and performs no fetch.
- Index statuses: static `not connected` for all, labeled mock/stub; never derived from any API.

## Plan

1. Build the four pages per the field tables above, reusing `wizard-ui` classes and Slice A conventions; no fetch, no storage writes.
2. Add Jest specs under `apps/admin/src/app/tenant-onboard/integrations/` covering: masked input types, no fetch call, no storage write, webhook URL display, VERIFY markers on generic page, stub-notice handlers, index statuses labeled stub.
3. QA gate (owner: testing + QA agents + team lead): run the scoped suite with coverage (`cd apps/admin && npx jest --runInBand --coverage`), static analysis (`npx tsc --noEmit` from `apps/admin`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | Config UI only; buttons stub-noticed, zero fetch in the slice | No integration-config endpoint exists in the frozen client, and inventing one would be a new contract owned by no ticket; the spec's handoff assigns live mode/provider selection to TKT-156c/future tickets. A UI that cannot transmit a secret cannot leak one. | Wiring to a guessed `/v1/integrations` path (rejected: contract invention; would fail honestly at best and silently at worst). |
| 2026-11-05 | Secrets kept in component state only, never persisted | The corpus puts live-key storage in the platform secret store at cutover (TKT-156c); browser persistence of a tenant Stripe secret would be plaintext storage on the client, a security defect per house rules. | localStorage "remember this key" (rejected: plaintext secret storage, forbidden). |
| 2026-11-05 | Webhook URL displayed from `opsBase()` + path pattern, labeled display-only | The ops webhook ingress path is established by TKT-156b; displaying the derived URL lets the tenant configure the provider side now, while the label prevents it being mistaken for a verified endpoint. | Hardcoded production webhook host (rejected: env-specific value in code; `opsBase()` is the established seam). |
| 2026-11-05 | Generic slot shows pattern examples with VERIFY markers, no provider selected | The spec fixes no provider for the generic slot; displaying examples with VERIFY markers preserves the pattern without implying adoption. | Picking SMTP/analytics as the provider (rejected: that's a provider ticket's decision, not a UI slice's). |

## Acceptance criteria

- [ ] AC1 — Routes exist: `test -f apps/admin/src/app/tenant-onboard/integrations/page.tsx && test -f apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx && test -f apps/admin/src/app/tenant-onboard/integrations/calendar/page.tsx && test -f apps/admin/src/app/tenant-onboard/integrations/generic/page.tsx && echo routes-ok` prints `routes-ok`.
- [ ] AC2 — Zero network calls: `grep -rn "fetch(" apps/admin/src/app/tenant-onboard/integrations/ | wc -l` prints `0`.
- [ ] AC3 — Zero secret persistence: `grep -rni "localStorage\|sessionStorage\|document.cookie" apps/admin/src/app/tenant-onboard/integrations/ | wc -l` prints `0`.
- [ ] AC4 — Secrets masked: `grep -c 'type="password"' apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx` prints `>= 2` and `grep -c 'autoComplete="off"' apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx` prints `>= 2`.
- [ ] AC5 — Webhook URL displayed: `grep -c "opsBase()" apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx` prints `>= 1` and `grep -c "/v1/stripe/webhook" apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx` prints `>= 1`.
- [ ] AC6 — Stub notices present: `grep -rln "out of scope for this slice" apps/admin/src/app/tenant-onboard/integrations/ | wc -l` prints `4`.
- [ ] AC7 — Generic VERIFY markers: `grep -c "VERIFY" apps/admin/src/app/tenant-onboard/integrations/generic/page.tsx` prints `>= 1`.
- [ ] AC8 — No provider SDK: `grep -rni "stripe(\|@stripe\|googleapis\|oauth" apps/admin/src/app/tenant-onboard/integrations/ | wc -l` prints `0`.
- [ ] AC9 — Scoped tests green: `(cd apps/admin && npx jest --runInBand src/app/tenant-onboard/integrations)` exits `0`.
- [ ] AC10 — Typecheck green: `(cd apps/admin && npx tsc --noEmit)` exits `0`.
- [ ] AC11 — Doc-integrity gate green: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION 0`.

## Verification

```bash
test -f apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx && echo routes-ok  → routes-ok
grep -rn "fetch(" apps/admin/src/app/tenant-onboard/integrations/ | wc -l  → 0
grep -rni "localStorage\|sessionStorage\|document.cookie" apps/admin/src/app/tenant-onboard/integrations/ | wc -l  → 0
grep -c 'type="password"' apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx  → >= 2
(cd apps/admin && npx jest --runInBand src/app/tenant-onboard/integrations)  → exit 0
(cd apps/admin && npx tsc --noEmit)  → exit 0
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION 0
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- Stakeholder may expect connect buttons to work; the stub notice names this ticket so the expectation is traceable to the backend ticket that owns wiring.
- If ops later ships an integrations endpoint, the stub handlers are the single seam to replace — no other page depends on them.

## Files touched (TKT-316b)

- `docs/tickets/TKT-316b-tenant-admin-integrations-build.md` — this ticket (created, docs-only cut; no `apps/` paths in this commit).
