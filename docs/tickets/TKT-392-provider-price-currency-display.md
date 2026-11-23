<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-392 — Show the tenant currency next to the provider session-price input

- **Type:** patch
- **Priority:** P3
- **Tags:** frontend
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) frontend-dev; (pending) QA/closer
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`

<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

## Goal

A provider entering a session price sees which currency the amount is denominated in, so "12.50" isn't ambiguous. Storage/wire shape is unchanged (TKT-293k R3/P2: integer minor units, tenant currency from `public.tenants.currency`, no currency column on providers).

## Background / context

User observation (2026-11-23): "293k why no input and cell for currency" → "at least it should be displayed so provider knows don't you think". TKT-293k's ruling deliberately has NO per-provider currency field — the amount is denominated in the tenant's currency. But `apps/web/src/app/provider/profile/profile-form.tsx` renders only a bare text input with the help text "Major units (e.g. 12.50). Leave empty to unset; 0 is a free session." — no currency anywhere. The provider cannot tell what currency they're pricing in.

## Requirements

- **R1 — Display only, MINIMAL fetch (user ruling 2026-11-23).** Resolve and display the tenant currency (e.g. a label or suffix on the Session price field). The user ruled "only fetch minimal details not full tenant row" — do NOT call `getTenant` (which returns the full `TenantDetail` at `GET /v1/tenants/{slug}`). Add a minimal read endpoint (`GET /v1/tenants/{slug}/currency` or equivalent, ops + gateway + web client) returning ONLY `{ currency }` (read-only, tenant-scoped, same auth posture as `GetTenant`). Do NOT add a currency column on providers or a currency input, do NOT change `session_price_minor` storage/wire, do NOT let the provider change currency.
- **R2 — No fabrication.** If the tenant currency is absent/unavailable, show an honest "currency not set" notice — never invent a default (TKT-293k Risk: `tenants.currency` nullable).
- **R3 — Fail-open display.** A failure to fetch the tenant currency must not block the profile form or the price save; degrade to the honest notice.
- **R4 — Both surfaces.** The shared `ProfileForm` is rendered by both the standalone provider profile page and the join wizard's ProfileStage — the display must work on both.

## Scope

- In scope: display the tenant currency in the shared `ProfileForm` next to the Session price field; resolve it via the existing tenant-journey client; honest notice when unavailable.
- Out of scope: no currency column on providers, no currency input, no change to `session_price_minor` storage/wire/parse, no exponent handling.

## Implementation details

- Ops: add a minimal tenant-currency read endpoint in `apps/ops/TenantJourney/` (e.g. `GET /v1/tenants/{slug}/currency`) returning only `{ currency }`, tenant-scoped with the same auth posture as `GetTenant`; never the full `TenantDetail`.
- Gateway: add the thin client verb in `apps/gateway/src/tenant-journey/` mapping the currency-only response (no `TenantDetail`).
- Web: add `getTenantCurrency(slug)` to `apps/web/src/lib/tenant-journey/api.ts`; `ProfileForm` consumes it (react-query) and renders the currency label/suffix next to the Session price input; on error/absent show "currency not set"; never block the price save.
- No provider-journey API/store/proto/model change; `session_price_minor` untouched.

## Verification

Evidence is filled by the implementer at QA. Required: named spec outputs proving the currency label renders (standalone page + wizard), absent-currency honest notice, and an AC4 grep proving no currency input added.

## Decision log (reasoning required)

| Date | Decision | Reasoning |
|---|---|---|
| 2026-11-23 | Cut as a display-only patch, not a reopen of TKT-293k | The currency-denomination ruling (R3/P2) stands; the gap is purely that the provider can't see the tenant currency. No storage/wire change. |

## Acceptance criteria

- [ ] AC1 — ProfileForm displays the tenant currency label/suffix next to the session-price input on the standalone page. Pass bar: `grep -c '<currency token>'` over `apps/web/src/app/provider/profile/profile-form.spec.tsx` ≥1 and named test passes.
- [ ] AC2 — Same on the join wizard ProfileStage (spec).
- [ ] AC3 — Absent tenant currency shows an honest "not set" notice, never a fabricated default (named fixture).
- [ ] AC4 — No change to `session_price_minor` storage/wire/parse; no currency input added (grep: no editable currency control).
- [ ] AC5 — QA ladder green; close cites SHAs.

## Audit

| Date | Owner | Gate / commit | Result |
| ---- | ----- | ------------- | ------ |
| 2026-11-23 | project-manager (author/cutter) | Cut | Draft cut; no QA yet. |

## Risks / open questions

- Zero-exponent currencies (JPY) and the exponent-2 assumption remain TKT-293k risks; this ticket only displays the currency code, does not fix exponent handling.
