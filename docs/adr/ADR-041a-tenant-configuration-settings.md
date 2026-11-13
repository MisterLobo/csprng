<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-041a — Tenant configuration settings (lettered sibling of accepted ADR-041)

- **Status:** proposed
- **Tags:** backend, security — **no `architecture` tag.** The author is the architect; an `architecture` tag would self-route structural review to the author (ADR-012a, ADR-038a, ADR-043a carry the same recorded reason). `backend` routes `backend-lead`; `security` routes `security`. Both review the whole text; acceptance is the user's alone; no agent flips `reviewed` or `accepted`.
- **Date:** 2026-11-13
- **Linked ticket:** `docs/tickets/TKT-362-tenant-configuration-settings-adr.md` (this ADR must be `accepted` before any journey slice builds on its configuration decisions)
- **Author:** architect · **Reviewers:** `security` + `backend-lead` — **both full re-reads owed; neither has read this text.** This ADR is a draft; acceptance is the user's alone; no agent sets `reviewed` or `accepted`. House floor **`B−`**.
- **Parent ADR:** `docs/adr/ADR-041-tenant-admin-journey-transport.md` (accepted — user, 2026-11-12, recorded in its review record; untouched by this file). This is a **lettered sibling**, the corpus form for pinning rulings against an accepted artifact (ADR-012a, ADR-038a, ADR-043a, ADR-008a). ADR-041 remains `accepted` and **cited byte-identical**; every constraint ADR-041 records is carried by citation, never rewritten, never widened. ADR-008a, ADR-012, ADR-038 (and its lettered sibling ADR-038a), ADR-043, ADR-039, ADR-029 and ADR-007 are likewise cited, never edited.

> **Authoring-time disclosure (2026-11-13):** the parent ADR-041's amendment history records a rejected lettered-sibling route for *its own* D13 (2026-11-11 Decision-log row: "In-place `D13` selected over the lettered sibling `ADR-041a`"). That ruling bound **ADR-041's D13 only**. This file is the different case: a **new axis set** ruled by the user on 2026-11-13 (TKT-362 Background, verbatim user direction), not an amendment of ADR-041's text — so the lettered-sibling form is correct here and ADR-041 is untouched.

## Purpose

The tenant-admin journey (ADR-041, accepted) names its carrier, its step map and its allowlist, but it pins **no tenant-owned configuration surface** beyond what a page happens to carry. On 2026-11-13 the user ruled a set of additional configuration axes onto the tenant-admin journey (TKT-362, verbatim direction below): **payout release**, **booking fee**, **recording storage add-on**, **booking/cancellation windows**, and the **org-as-tenant class**. This ADR pins those five — **exactly those five** — as configuration the tenant owns: each axis is a tenant-owned policy-class surface, rendered mask-only, audited on write/decline/error, fail-closed on unreadable state, with nothing priced, no values minted, and nothing persisted platform-side that the tenant owns at its own provider. It decides the shape, not the build; every enforcement obligation stays unbuilt until the user accepts this ADR and the paired tickets land under their own gates.

The user's direction (2026-11-13 conversation, verbatim, recorded in TKT-362):

> "amend ADR-041 as ADR-041a on the additional configuration settings for tenant: payout release schedule; booking fee type (commission/surcharge) and amount (%/fixed); whether they opt-in to recording storage add-on; booking/cancellation windows"

with the follow-ups:

> "whether the tenant is org-as-tenant (they are an institution building their own marketplace and invite their provider-members)"
>
> "the cadence is the policy"
>
> "ADR-041a if not reserved/taken" (available, confirmed — TKT-362)

Nothing below re-derives those words or invents beyond them. Anything not ruled by them is an explicit **Deferred** row with an owner and a trigger, never a decision smuggled in.

## Audience

- **architect:** owns this ADR — the five-axis fence (D1) and the per-axis pins (D2–D7); author.
- **security:** reviews the `security` half — the fail-closed custody posture of D2's tenant-owned Stripe policy boundary (the platform never knows, holds, logs or sees a tenant payout cadence value), the mask-only discipline (D7) on every read, the audit-classes-only rule, the no-self-grant rule on D4's toggle, and the read-only/no-re-class rule on D6.
- **backend-lead:** reviews the `backend` half — buildability of D2–D6 at the ADR-041 seam at HEAD, the `org_booking_policies` citation honesty (D5), the audit-class naming discipline (D2/D3), the Deferred rows' owners and triggers, and the enum/class vocabularies (D2 `net-days|weekly|monthly|on-request`, eligibility `session_complete|dispute_window_closed|manual_admin_release`; D3 `commission|surcharge` × `%|fixed`).
- **product:** owns Deferred D-A (fee amount/base/accrual — the only fee ruling outstanding) and is a co-owner of D-B and D-D; nothing here assigns work to product beyond those rows.
- **project-manager:** owns the ADR index row for this file on promotion; the user owns acceptance.
- **devops-qa:** the doc-integrity gate stays read-only; no ADR is edited by it.

## Context

Facts only. Each claim is checkable at the cited location. HEAD is `3f6ad82526fd8757830be94d1817481d278b029a` (`docs(tickets): cut TKT-362 ADR-041a tenant configuration`); the working tree carries other lanes' uncommitted edits, none of which this ADR reads or edits. Every line anchor below was re-measured at HEAD on 2026-11-13.

**ADR-041 (accepted, `docs/adr/ADR-041-tenant-admin-journey-transport.md:5`) is the carrier this configuration rides.** The tenant-admin journey lives under `/tenant-onboard/*` and `/settings/tenant` on the tenant origin of `apps/admin`, calling `apps/ops` REST under `/v1/*` (ADR-041 D1, `:43`); core remains the sole domain authority (D2, `:49`); tenant scope derives from the server-validated tenant session, never the slug (D3, `:55`); a narrow allowlist governs operations (D4, `:73`); mutations are idempotent, CSRF-bound, request-traced and audited (D5, `:91`); failure behavior is explicit and fail-closed (D6, `:101`); pre-configured and tenant-supplied values remain separate (D7 of ADR-041, `:109`); and the journey contract — step map, operation binding, checklist rule — is pinned by ADR-041 D9 (`:121`; the `settings` step binds `patchTenant(slug, { timezone?, currency?, website? })` at `:140`). **This ADR adds no operation to the ADR-041 allowlist and edits none of those pins.** The axes below are *tenant-owned configuration surfacing* through the same carrier under the same discipline; nothing here widens the allowlist, reverses any denial, relaxes any gate, or creates a second path to the tenant record.

**The custody boundary for money-side tenant policy already exists and is not re-litigated.** ADR-008a (`docs/adr/ADR-008a-connect-adoption-tenant-marketplace.md`), accepted by the user 2026-11-13 (its Decision log, final row), pins the tenant→provider money leg as **tenant-owned Standard Connect**: each tenant that runs a marketplace operates its own Stripe account, providers are the tenant's connected accounts (ADR-008a D1, `:54-56`), the platform is **never a conduit** — no Transfer lane, no platform custody of any standing Connect credential, no provider KYC observation (D2, `:58-62`) — and the platform is MoR on the B2B SaaS leg only; the tenant is MoR on the B2C leg (as reaffirmed via ADR-029 D1, `docs/adr/ADR-029-settlement-merchant-of-record.md:166`). ADR-008a's D7 (`:84-86`) is a scope fence of the same class this file carries. **A tenant's payout cadence is an attribute of the tenant's own Stripe custody; it is not, and has never been, platform state.** TKT-362's user direction ("the cadence is the policy") adds exactly one thing to that boundary: the journey *surfaces* the tenant's own policy-shape choice, mask-only, and the policy decides at the tenant's own Stripe.

**The recording-storage add-on has no economics in this ADR's lane, and never will.** ADR-012 (`docs/adr/ADR-012-premium-feature-gating.md`), accepted by the user (`d4d18327c docs(adr-012): accepted by the user`), pins the entitlement inventory: the platform `recording_gb` envelope row at `:107` (not built at HEAD), the tenant-layer catalog pattern exemplified by `catalog_attestation` at D7.2 (`:126`) — opt-in, platform-verified, tenant-pays, mask-only, fail-closed at admission — the D7.5 extensibility rule ("a new gate is a new inventory row plus the same fail-closed class plus `PlanCatalogLock` coverage… adding a row is an ADR amendment", `:137`), the mask-only surface discipline (D4, `:81-83`), and the audit obligations (D6, `:89-91`). **The SKU for a recording-storage add-on is an ADR-012 catalog row and nothing else; this file never names, prices or meters it.** It pins only the tenant-admin journey's opt-in/disable toggle surface (D4 below).

**The booking/cancellation windows live in-tree already; nothing here re-mints them.** The typed carrier is `tenant.org_booking_policies`: the tenant-template `CREATE TABLE` at `apps/core/migrations/000020_availability_ddl.up.sql:121-130` (columns `org_id` text PK, `consumer_cancel_refund_48h`, `consumer_cancel_refund_24h`, `consumer_cancel_no_refund_under_24h`, `no_show_grace_minutes`, `created_at`, `updated_at` — transcribed from the Bun struct at `apps/core/internal/models/availability.go:107-121`), materialized per tenant by `EnsureTenantSchema`. The S3 (`org_booking_policies`) **writable vocabulary** at HEAD is exactly eight keys — `consumer_cancel_refund_48h`, `consumer_cancel_refund_24h`, `consumer_cancel_no_refund_under_24h`, `no_show_grace_minutes`, `min_booking_notice_minutes`, `max_advance_book_days`, `industry`, `reminder_tiers` — at `apps/core/internal/bookingconfig/allowlist.go:34-39` (`writableOrgPolicies`), bound by the TKT-145 writer matrix (S2 refund flags `:71`, S3 policy JSONB / extended keys `:72`, the per-object writable-key list at `:124-128`; TKT-145 is `done`, 67aa0ca) and by the ADR-007 §8.5 sketch (`docs/adr/ADR-007-booking-scheduling-engine.md:738-752`) and §5.3 refund block (`:525-539`). Honest tree-state note: at HEAD the typed table materializes only the four refund/grace columns; the four extended keys are *writable allowlist vocabulary* for the same object class whose storage home is assigned to `org_booking_policies` ("storage home = typed `org_booking_policies` R4", TKT-145 S3, `:72`) — their concrete materialization (columns vs a JSONB carrier) is **not decided, not minted, and not migrated here**; a migration is out of this ADR's scope by construction (Non-goals).

**The org-as-tenant class is decided at onboarding and is exhaustive.** The ADR-038 family pins it: ADR-038 (accepted) carries the absorbed amendment as points 5/7/8 — org-as-tenant vs non-tenant org distinguished at org-creation time, decided before the org exists (`docs/adr/ADR-038-vertical-policy-subject.md:738`); the tenant-local `orgs` table with the sentinel convention — `NULL` = non-tenant org, `uuid.Nil` = org-as-tenant, any third value forbidden by CHECK (`:742`); the table created by the amendment's implementation (`:744`); intra-row metadata, never a resolvable FK / join key, and the promotion path explicitly out of scope (`:738`, `:781`). The lettered sibling ADR-038a (accepted, user 2026-11-06) pins the same as **D5** (`docs/adr/ADR-038a-vertical-policy-subject.review-backend-r15.md:46`), the **sentinel mapping** (`:50`–`:54`, exhaustive, no third value, the CHECK `tenant_id IS NULL OR tenant_id = '00000000-0000-0000-0000-000000000000'`, the door rule), and **D8** (`:56`). TKT-317 (`docs/tickets/TKT-317-orgs-schema-carrier.md`, `done`) shipped the carrier: the Bun model `apps/core/internal/models/orgs.go` (struct `:31-35`, `OrgsSentinel` `:42`, `IsOrgAsTenant` `:84-96`, `ResolveOrgTenantSchema` with the door rule `:99-118`, `OrgsChecks` `:51-54`) and the ERD rows (`docs/architecture/schema-erd.md:365-370`, the FK relation at `:467`). **The classification exists at HEAD; this ADR pins only how the journey displays it — read-only.**

## Decision

**D1 — Scope fence: five tenant-owned configuration axes, surfaced on the tenant-admin journey; nothing else.**

This ADR pins **only** the surfacing — never the economics, never the custody mechanics, never a new domain — of exactly these five axes, cited by name:

1. **`payout release`** — the tenant's own Stripe Connect payout-release **policy shape** (D2);
2. **`booking fee`** — the booking-fee **class**: commission vs surcharge, amount shape only (D3);
3. **`recording storage add-on`** — the tenant-admin **toggle** surface only; no economics (D4);
4. **`booking/cancellation windows`** — cite `org_booking_policies`, mint nothing (D5);
5. **`org-as-tenant class`** — read-only, onboarding-time classification, displayed at the journey (D6).

ADR-041 is cited, never widened, never edited: every axis rides the ADR-041 carrier (D1 of ADR-041, `:43`), the ADR-041 operation-allowlist discipline (D4 of ADR-041, `:73`) — this file adds **no** operation to it — the tenant-session authority rule (D3 of ADR-041, `:55`) and the ADR-041 fail-closed failure contract (D6 of ADR-041, `:101`). No axis in this file is a new domain authority; each is a **configuration surface** over state whose home is named. No axis may be read as adding a sixth (or any width-crossing) configuration class: anything not named above is out of this ADR entirely — including, without limit, SKU rows, prices, amounts, meter constants, retention windows, promotion paths and re-class flows (see **Non-goals** and **Deferred**).

**D2 — Payout release policy: tenant-owned Stripe Connect custody; the journey pins the policy *shape* only; the platform never knows, holds, logs or sees a value.**

The tenant's payout release cadence is an attribute of the tenant's own Stripe custody (ADR-008a D1/D2, `docs/adr/ADR-008a-connect-adoption-tenant-marketplace.md:54-62`; the two-MoR split, ADR-029 D1, `docs/adr/ADR-029-settlement-merchant-of-record.md:166`). Consistently with that boundary:

- **The platform never knows, holds, logs or sees the tenant's payout release *values*.** No value — a net-days count, a weekly/monthly anchor, an on-request condition set, an eligibility date — is ever platform state. The **policy decides at the tenant's own Stripe**; the platform is not a decision point on this axis and cannot become one. The platform spine **never persists a payout schedule row of any Stripe-Connect flavor and can never recover it**; no platform code path stores, proxies, reads, derives or backfills one. Any future proposal to persist one re-opens ADR-008a's custody class and requires a user ruling recorded against this file and ADR-008a — not a build ticket.
- **The journey's configuration pins policy *shape* only**, as closed vocabularies:
  - **class ∈ {`net-days`, `weekly`, `monthly`, `on-request`}** — the cadence *class* the tenant selects;
  - **eligibility class ∈ {`session_complete`, `dispute_window_closed`, `manual_admin_release`}** — the release-eligibility *class* the tenant selects;
  - **render class (mask-only)** — the only shape any surface renders.
- **Audit IDs and versioned policy only.** Every write, decline or error on this axis writes an audit row carrying **identifiers, versions, hashes and `policy_version` only** — never a value, never a schedule, never a name, never a provider/consumer identifier (D7). The audit action classes are **`TenantPayoutPolicyChanged`** (success) and **`TenantPayoutPolicyChangedFailed`** (write refused / declined / errored). The concrete closed-vocabulary entries and the emitter are pinned by the paired build ticket at the audit seam ADR-041 D5 names (`docs/adr/ADR-041-tenant-admin-journey-transport.md:91-99`); this ADR pins the classes and the discipline, not the code.
- **Refusal fail-closed on a missing or corrupt row.** An absent, unreadable or ambiguous policy-shape row is a **refusal** — no rendering of a guessed shape, no defaulted class, no invented eligibility, ever. There is no default on this axis, and "no row" is never read as "any class".
- **No values and no defaults ship on the platform.** No net-days number, no weekly anchor, no monthly day-of-month, no on-request condition set, no eligibility window, no default of any of them, is encoded in this ADR, in any platform catalog, in any column, or in any seed. Building any of them requires a new ruling.
- **Every read renders mask-only at the journey.** A configured shape renders mask-only (e.g. "a payout policy is configured" with the class identifier as the only rendered fact — never the values, never the schedule, never a rate). Editing is explicit and audited (D7); absence renders as absence, honestly ("no payout policy configured"), never as a fabricated default.

*Reasoning:* the cadence is the tenant's policy — the user's 2026-11-13 words ("the cadence is the policy") — and a policy whose values live only at the tenant's own Stripe cannot be leaked by this platform, because it was never here. The class vocabulary exists so the journey can surface the *shape* of the thing the tenant already governs, without the platform acquiring custody of the thing itself. The audit classes exist because every configuration act on this axis must be attributable without becoming a second copy of the policy — IDs and versions attribute; values would duplicate custody.

**D3 — Booking fee: class existence only — type ∈ {`commission`, `surcharge`}, amount shape ∈ {`%`, `fixed`}; values are Deferred (D-A); the two-MoR split permits both.**

- **Type ∈ {`commission`, `surcharge`}**, defined, both permitted, and nothing else:
  - **`commission`** — the fee is **deducted from the provider's share** (the platform/tenant deduction class; the consumer-facing total is unchanged by the fee's existence);
  - **`surcharge`** — the fee is **additive to the consumer total** (the consumer-facing total carries the fee on top of the session price).
- **Both classes are permitted by the two-MoR split** (ADR-029 D1, `docs/adr/ADR-029-settlement-merchant-of-record.md:166` — the tenant is MoR on the B2C leg, including the booking fee); this ADR does not choose between them, does not rank them, and does not admit a third.
- **Amount shape ∈ {`%`, `fixed`}** — the fee is expressed either as a percentage or as a fixed amount. **Defined here, nowhere else.**
- **Amount value (bps/cents), the base point of accrual (provider gross vs consumer total), and accrual timing are Deferred D-A (owner: product; trigger: user/product ruling).** Nothing about any of the three is decided, implied, exemplified, or seeded here; `%` and `fixed` name *shapes*, not numbers.
- **The journey surfacing classifies fields; it ships no amount.** The journey may render the class (`commission`/`surcharge`), the shape (`%`/`fixed`), and the presence-of-configuration — mask-only (D7) — and must not ship, render unmasked, or coerce a value, a base point, or a timing.
- **Mask-only rendering of any configured value at every surface** (D7): no fee amount, bps, cents, currency, base-point or timing ever renders raw at any seam.
- **Audit pair on write:** **`TenantBookingFeeClassChanged`** (success) / **`TenantBookingFeeClassChangedFailed`** (refused / declined / errored) — IDs and versions only (D7).

*Reasoning:* the user ruled the fee axis verbatim as "booking fee type (commission/surcharge) and amount (%/fixed)". The ruling fixes the **class** and the **shape**; it does not fix the amount, the base, or the timing, so fixing them here would be invention. The commission/surcharge split exhausts the two MoR-attribution poles the two-MoR model already recognizes, which is why no third class is admitted. The Deferred D-A row exists precisely so the build cannot invent the missing piece silently.

**D4 — Recording storage add-on: toggle surface only; economics live at ADR-012's catalog and never enter this file.**

- **The journey surfaces a tenant-admin opt-in/disable toggle for the recording-storage add-on. That toggle is all this file pins.** No SKU, no price, no meter, no cadence, no envelope constant, no plan assignment — **nothing** of the economics; those live at ADR-012's catalog (`docs/adr/ADR-012-premium-feature-gating.md:126` — the `catalog_attestation` tenant-layer pattern; the D7.5 "new gate = new inventory row plus the same fail-closed class plus `PlanCatalogLock` coverage" extensibility rule at `:137`; the mask-only surface discipline at `:81-83`; the audit obligations at `:89-91`). **Economics never merge into this file.**
- **Entitlement present → toggle enabled and persisted, mask-only. Entitlement absent → refusal.** The toggle reflects the ADR-012 entitlement only:
  - **(evidence) entitlement present** in ADR-012's catalog row for the recording-storage add-on ⇒ the toggle is enabled; persisting an opt-in/disable act on it is a tenant-admin mutation under ADR-041 D5 (`docs/adr/ADR-041-tenant-admin-journey-transport.md:91`); the persisted state renders mask-only;
  - **else refusal** — absent evidence (no row, unreadable row, ambiguous row, absent verifying seam) is a **refusal**, never an assumed opt-in, never an assumed entitlement, never a placeholder SKU; the refusal is honest and explicit.
- **Cannot self-grant.** No path — journey, settings, toggle, admin, retry, refresh — grants the entitlement to the tenant. Self-grant is a forbidden transition class on this axis, not a bug to tolerate.
- **Cannot refuse silently.** A refusal is always explicit: a statement that the add-on is not entitled (or that its state is unreadable — fail-closed, D7), never a disabled control with no reason, never a silent no-op, never an optimistic "enabled" persisted without evidence.
- **Render mask-only** (D7): the toggle renders the entitlement's presence/absence class only; no meter, no GB, no counts, no plan internals.
- **Audit row** on every toggle write / refusal / error — IDs and versions only (D7). The concrete action name is pinned at the paired build ticket in the emitter's closed vocabulary; this ADR pins the row's existence and discipline, **not** a name.
- **Storage used/free render only as coarse buckets** — e.g. the fact-class "some/none" as a coarse bucketed signal at most; **no raw bytes or GB renders unmasked at any seam by this ADR**. No number of bytes, GB, percent-used, or free-space count is pinned, rendered, metered, or logged here.
- **The SKU row itself is Deferred D-B** (ADR-012 amendment lane; owner product/user + security; trigger = user ruling) — not this file's, not this cycle's.

*Reasoning:* the user ruled "whether they opt-in to recording storage add-on" — the *opt-in decision*, not the product. ADR-012's catalog is the only seat for entitlement economics in this corpus (`:126`, `:137`); duplicating any of it here would create two authorities for one SKU and a Personal-Light pricing hole exactly where the corpus forbids one. The toggle is the journey-side affordance for the catalog row's presence — nothing more.

**D5 — Booking/cancellation windows: cite, never mint — `org_booking_policies` at re-measured HEAD.**

- **`org_booking_policies` (ownership schema `tenant.org_booking_policies`) is the only windows carrier.** Re-measured at HEAD 2026-11-13:
  - the typed tenant-template table — `CREATE TABLE tenant_template.org_booking_policies ( org_id TEXT PK, consumer_cancel_refund_48h BOOLEAN NOT NULL DEFAULT true, consumer_cancel_refund_24h BOOLEAN NOT NULL DEFAULT true, consumer_cancel_no_refund_under_24h BOOLEAN NOT NULL DEFAULT true, no_show_grace_minutes INTEGER NOT NULL DEFAULT 15, created_at, updated_at )` — `apps/core/migrations/000020_availability_ddl.up.sql:121-130` (materialized per tenant by `EnsureTenantSchema`);
  - the Bun struct with the same column set — `apps/core/internal/models/availability.go:107-121`;
  - the S3 writable vocabulary (exactly eight keys, verbatim): `consumer_cancel_refund_48h`, `consumer_cancel_refund_24h`, `consumer_cancel_no_refund_under_24h`, `no_show_grace_minutes`, `min_booking_notice_minutes`, `max_advance_book_days`, `industry`, `reminder_tiers` — `apps/core/internal/bookingconfig/allowlist.go:34-39`;
  - the TKT-145 writer matrix S2/S3 cells (ALLOW on org keys for own `org_id` same `kid`; DENY elsewhere) — `docs/tickets/TKT-145-booking-config-authz.md:71-72`; the per-object writable-key list — `:124-128`;
  - the ADR-007 sketches — §8.5 `docs/adr/ADR-007-booking-scheduling-engine.md:738-752`; §5.3 `:525-539`.
  - Honest tree-state note (binding on review): at HEAD the typed table materializes the four refund/grace columns only; the extended keys' storage home is assigned to `org_booking_policies` per the S3 R4 assignment as written (`TKT-145:72`); their concrete materialization is not decided here and is not a license to mint a column, a table, a JSONB carrier, or a parallel store.
- **The eight keys above are the entire vocabulary this axis may surface. No new key is typed or minted by this ADR.** No `cancellation_window`, no `no_show_cutoff`, no `reschedule_*`, nothing. The journey writes only rows whose keys exist at HEAD, and reads only what exists.
- **The journey surfaces mask-only render of whatever exists.** Presence/class-only renders (e.g. "a cancellation policy is configured"); no value, tier, minute-count or tier-map renders unmasked at any seam (D7).
- **The journey write rows ride the same S3 gates as the rest of the matrix** — org:admin, own `org_id`, same `kid`, per the TKT-145 S3 cell (`:72`) and the ADR-004 org:admin rule it cites; all non-org:admin cells remain DENY (403 + denial audit). No path in the journey widens, narrows, or re-routes that matrix; there is no journey-only exemption.
- **Any desire for new window vocabulary requires a named TKT-145 amendment** (or its successor TKT-152 enforcement lane), authored and reviewed under that ticket's gates — **not this file, not a build ticket's discretion**. A reviewer who wants a ninth key must cut the amendment; this ADR never admits it.
- **Refuse-by-default for unknown keys, ever.** Any key outside the HEAD vocabulary — from client, from wire, from body, from future drift — is refused (422 class, denial audit), never dropped, never coerced, never stored.
- **This ADR forbids a parallel copy.** No settings store, JSON column, wizard state, journey cache, audit-duplicating ledger, or shadow table may hold a second copy of these windows under any name. One carrier, one authority; the journey renders it, mask-only.

*Reasoning:* the user ruled "booking/cancellation windows" as a citation axis, not a design axis. TKT-145 already owns the vocabulary and the matrix; a second vocabulary would fork the one artifact that makes these keys fail-closed comprehensible to every layer that reads them.

**D6 — Org-as-tenant class: read-only at the journey, fixed at onboarding, never mutable there, no third class.**

- **Onboarding-time classification.** The class is decided at org-creation time, before the org exists, per the accepted ADR-038 family: ADR-038 (accepted) point 5 (`docs/adr/ADR-038-vertical-policy-subject.md:738` — distinguished at org-creation time; promotion path explicitly NOT in scope), point 7 (`:742` — sentinel convention), point 8 (`:744`); ADR-038a (accepted, user 2026-11-06) **D5** (`docs/adr/ADR-038a-vertical-policy-subject.review-backend-r15.md:46`), the **sentinel mapping** (`:50-54`) and **D8** (`:56`).
- **The sentinel is exactly two values.** `tenant_{tid}.orgs.tenant_id = uuid.Nil` (`'00000000-0000-0000-0000-000000000000'`) marks an **org-as-tenant** (its own row, `tenant_id = uuid.Nil`); **`NULL`** marks a **non-tenant org** (participation row in a tenancy it does not own). **No third class exists and no third value may exist** — enforced by the `OrgsChecks` CHECK (`apps/core/internal/models/orgs.go:51-54`), the ADR-038a D7 mapping (`ADR-038a:50-52`), and the ERD rows (`docs/architecture/schema-erd.md:365-370`). "No third class" is an invariant of this ADR, not a preference.
- **Read-only post-onboarding, at the journey, ever.** The class is displayed by the tenant-admin journey as **read-only** state; there is no control, toggle, patch path, or affordance at the journey that changes it. Not at `/settings/tenant`, not on any wizard page, not under the ADR-041 allowlist, not via `patchTenant`.
- **The class is not mutable at journey time — full stop.** A class change **requires a new tenancy** (an org-as-tenant today is one because onboarding created its tenancy; it cannot "become" non-tenant, and a non-tenant org cannot become org-as-tenant inside this flow).
- **UI per audience is per the TKT-316 family** (`docs/tickets/TKT-316-tenant-admin-onboard-mockup-family.md` — the tenant-admin onboard mockup family, `open`; its children TKT-316a… own the visible surfaces). This ADR pins what is displayed (two classes, read-only) and nothing about layout, copy or placement; the family owns presentation.
- **Nothing about this axis may lead to a "re-class" flow in this ADR.** The promotion path (non-tenant org → org-as-tenant) is **explicitly Deferred (D-D)** — it is ADR-038-excluded (`ADR-038-vertical-policy-subject.md:738`; `ADR-038a:46`), it is **not ruled here**, and **admission is never via this ADR, any journey slice, any settings toggle, or any ticket cut under this ADR**. No design, seam, hook, feature flag, or "future path" paragraph for promotion appears below; its existence as a concept is named once, here, to forbid it.
- **Audit:** there is no write path on this axis at the journey, so no write audit row is owed; any attempt to produce one is a defect of the door (orgs handle / CHECK / allowlist), not of this axis's UI.

*Reasoning:* the class is an onboarding invariant carried by a database CHECK and a door rule — the tree already fails closed (`apps/core/internal/models/orgs.go:51-54`, `:99-118`). A journey re-class affordance would be a second, weaker door into an invariant the database already enforces; the pin removes the affordance, not the invariant.

**D7 — Mask-only, audit IDs only, fail-closed everywhere, closed vocabulary; axes audit independently.**

Binding on **every** read/write of **every** D2–D6 axis row, and on every surface that renders them:

- **Every read of any axis row renders mask-only at every seam** — browser, journey API, ops relay, log line, error body, trace, metric label — per the ADR-012 D4 discipline (`docs/adr/ADR-012-premium-feature-gating.md:81-83`) and the ADR-041 D10 mask-only class it cites. No raw amount, no raw cadence, no raw GB, no plan internals, no catalog dump — ever, anywhere.
- **Every write, decline and error writes an audit row** — carrying **IDs, versions, hashes, policy_version only**. Never names, amounts, schedules, provider/consumer identifiers, org names, slugs, emails, or tenant legal names in any log/matter/row/metric/trace. The ADR-041 D5 audit posture (`docs/adr/ADR-041-tenant-admin-journey-transport.md:91-99`) and the ADR-012 D6 obligations with the named carrier (`docs/adr/ADR-012-premium-feature-gating.md:89-91`) govern; no new emitter API is invented by this ADR.
- **Fail-closed refusal class on unreadable, ambiguous or missing rows.** Unreadable row ⇒ refusal. Ambiguous row (two classes claimed, unknown vocabulary member, corrupt policy_version) ⇒ refusal. Missing row ⇒ refusal — **never** a default, never "empty ⇒ allowed", never a placeholder. The refusal is the same public shape regardless of which of the three fired (uniform refusal; no oracle).
- **No silent defaults ever** — on any axis, on any path, in any mode (dev, test-mode Stripe, prod). Test fixtures may carry values; product code never encodes one.
- **No cross-axis collapse into one row class.** D2–D6 each audit **independently** under their own action classes (D2 `TenantPayoutPolicyChanged`/`TenantPayoutPolicyChangedFailed`; D3 `TenantBookingFeeClassChanged`/`TenantBookingFeeClassChangedFailed`; D4 and D5 audit under their paired build tickets' classes at this same discipline; D6 owes no journey write class). One shared "settings changed" row that merges axes is forbidden: it destroys per-axis attribution, makes the failure taxonomy meaningless, and is indistinguishable from a cross-axis leak.
- **Closed vocabulary.** The class sets above are closed. Widening one — a sixth payout class, a third fee type, a second sentinel — is an amendment to this file, not an implementation detail.

## Alternatives rejected

| Candidate | Why rejected |
| --- | --- |
| Amend ADR-041 in place with these axes | Rejected: ADR-041 is accepted (user, 2026-11-12); editing it forks its review record. Lettered sibling is the corpus form for rulings pinned against an accepted artifact (ADR-012a, ADR-038a, ADR-043a, ADR-008a) — this file; ADR-041 is cited byte-identical |
| Ship platform-side defaults for payout release (e.g. default `net-days: 7`) | Rejected by custody class: the platform never knows, holds, logs or sees any cadence value; a default would make the platform the author of the policy it may not hold. No values, no defaults — ever (D2) |
| Pin the booking-fee amount/base/accrual now | Rejected: not ruled by the user; owner product; Deferred D-A. Fixing it here would invent contract the ruling does not carry |
| Record a platform copy of the tenant's payout schedule "for cache/preview" | Rejected: a persisted schedule row of any Stripe-Connect flavor is exactly what D2 forbids; a cache with a platform copy is a second custody for data the platform may not hold |
| Re-mint the windows as typed columns / a new JSONB setting / new keys | Rejected: TKT-145 owns the vocabulary and its matrix; new window vocabulary requires a named TKT-145 amendment, never this file, never a build's discretion (D5) |
| Surface `storage_used_bytes` / `storage_free_gb` raw on the journey | Rejected by D7 mask-only discipline: coarse buckets only; raw numbers are meter dumps at a browser seam |
| A "re-class" button on the org-as-tenant axis | Rejected twice over: ADR-038 excludes the promotion path outright, and D6 forbids any such flow existing in this ADR; class changes require a new tenancy, full stop |
| One shared `TenantSettingsChanged` audit row across D2–D6 | Rejected: cross-axis collapse; destroys per-axis attribution and the failure taxonomy; independent classes only (D7) |
| Journey-only exemptions from the S3 matrix (e.g. skip allowlist for "just this page") | Rejected: the journey rides the same gates as everything else (D5); a page-scoped waiver is an unreviewed widening of a `done` gate (TKT-145) |
| Fold the recording-storage SKU, price or meter into this file | Rejected: ADR-012's catalog is the sole economics seat; this file pins the toggle and refuses the rest (D4; non-goals) |
| "Evidence-optional" toggle (enable if the catalog read fails) | Rejected: fail-open at the admission seam is the exact failure class ADR-012 exists to prevent; absent evidence ⇒ refusal, explicitly (D4) |

## Consequences

**Positive**

- The tenant-admin journey gains five named tenant-owned configuration axes with one discipline — mask-only, audited, fail-closed — instead of five implicit ones invented per page.
- The payout-release axis carries the strongest custody posture available on this platform: the values are structurally elsewhere (the tenant's Stripe), so no platform breach can yield them.
- The booking-fee axis gains a closed class vocabulary consistent with the two-MoR split, with the open ruling (D-A) explicitly walled off from implementation.
- The windows axis adds zero new surface area: it renders what TKT-145 already gates and mints nothing.
- The org-as-tenant axis is display-only by construction; there is no re-class flow to misbuild.

**Negative**

- None of the five axes is built at HEAD. The journey at HEAD cannot persist any of them; the absence is recorded here, not papered over. Paired build tickets own the wiring; this ADR pins contract, not code.
- The D2 policy *shape* vocabulary is closed and small by design; product may want more classes (e.g. "hold until review") — each is an amendment to this file, never ambient.
- The D3 class ruling leaves D-A open; until product rules, no fee direction may ship — including any money-movement ticket that assumes a direction.
- The coarse-bucket storage render may be coarse enough to be useless for capacity planning; the honest alternative (raw GB) is forbidden by D7, and precision beyond buckets belongs to the paired build ticket's product ruling, not here.
- The org-as-tenant display can go stale between onboarding and render if the orgs row is edited outside the platform (restore-from-backup, direct SQL); the CHECK forbids third values at write time, but read-time tamper comparison is a door-rule concern (`apps/core/internal/models/orgs.go:99-118`) owned by the paired build ticket — this ADR declines to claim a detection mechanism it cannot cite as existing.

**Enforcement surfaces — required proofs, none present at HEAD.** Each bullet names tests that do not yet exist; asserting them here would assert proofs that are absent. The follow-up tickets own making them true:

- Tenant-admin client tests must prove: the org-as-tenant axis renders read-only with no control affordance; the recording-storage toggle disables with an explicit reason when the entitlement read returns absent/unreadable; mask-only render asserts (no raw `%`/`fixed` value, no raw GB, no raw cadence) on all five axes; the payout axis renders the absence state as absence.
- Ops/integration tests must prove: absent/corrupt/ambiguous axis rows produce the byte-identical uniform refusal on each of D2, D4, D5; the no-self-grant rule on D4 (no journey transition from absent-entitlement to enabled); the S3 matrix holds unchanged for journey writes (org:admin own-org ALLOW; all else DENY + denial audit); unknown keys at the wire 422 with denial audit.
- Audit tests must prove: `TenantPayoutPolicyChanged` / `TenantPayoutPolicyChangedFailed` and `TenantBookingFeeClassChanged` / `TenantBookingFeeClassChangedFailed` fire on success and on refusal respectively; audit payloads carry IDs/versions/hashes/`policy_version` and contain **no** amount, schedule, GB, org name, email, slug, or provider/consumer identifier.
- Door-rule tests for D6 already exist (`apps/core/internal/models/orgs.go` — `TestOrgsSentinelOnlyForOrgAsTenants`, `TestOrgsSentinelDoorRefused`; TKT-317, done); no new door-rule proof is invented here.

## Non-goals (explicit list)

- **No SKU** anywhere in this file — no recording-storage SKU, no fee SKU, no payout SKU, no plan row.
- **No pricing**, of any axis, in any unit, anywhere.
- **No amount / bps / cents** anywhere — the fee amount shape names `%` and `fixed`; no number exists here.
- **No payout schedule persist of any kind** — not a row, not a JSONB blob, not a cache, not a preview, not a backfill.
- **No new window vocabulary** — no ninth key, no renamed key, no "future" key, no re-minted carrier.
- **No promotion path** for a non-tenant org to become an org-as-tenant; no "re-class" flow, seam, hook, flag or ticket may be cut from this ADR.
- **No ADR-041 edit** — ADR-041 stands byte-identical; this sibling never annotates, supersedes, or widens it.
- **No build**, no migration, no code, no schema, no columns — nothing lands from this ADR except review of this text.
- **Nothing is accepted by this file's existence.** `Status` is `proposed`; acceptance is the user's alone.

## Deferred

| Item | Owner | Blocks | Trigger to revisit |
| --- | --- | --- | --- |
| **D-A — Booking-fee amount, base point of accrual, and accrual timing** — the bps/cents value ruling; the base (provider gross vs consumer total); the timing of accrual relative to capture/settlement | **product** (ruling), with `backend-lead` for carrier review when ruled | Any fee direction shipping; any TKT-316e/316f-class live fee flow; any money-movement ticket for the B2C leg's fee leg | User/product ruling recorded against this file (or a superseding ADR) |
| **D-B — Recording-storage add-on: economics and the SKU row** — the ADR-012 catalog amendment that would create the tenant-layer entitlement row alongside `catalog_attestation` (`docs/adr/ADR-012-premium-feature-gating.md:126`) and the platform `recording_gb` row (`:107`); until it lands, the toggle has no SKU to key against and no envelope to meter | **product/user + security** (ADR-012 amendment lane) | The D4 toggle being anything more than a stub component; any recording-storage billing, metering or enforcement; the TKT-316 family carrying a real add-on affordance | User ruling opening the ADR-012 amendment; the ruling names the row's class and meter or it does not exist |
| **D-C — Retention/erasure of settings-change artefacts** — how long setting-change audit artefacts, refusal rows and policy_version history are retained and how they are erased/passed to erasure | **product/legal** (ADR-043 D-2 lane — `docs/adr/ADR-043-minor-safeguarding-mode.md:298`) | Any retention claim on this axis's audit trail; any erasure-request handling touching these rows; the audit rows' interaction with TKT-180-class lifecycle work | The ADR-043 D-2 ruling; until then no retention or erasure semantics are claimed or built here |
| **D-D — Promotion of a non-tenant org to org-as-tenant (autonomy)** — explicitly **not ruled by this ADR, not enterable via this ADR, not enterable via the journey, not enterable via TKT-316** | **owner not ruled** (product ruling required; ADR-038 excludes the path — `docs/adr/ADR-038-vertical-policy-subject.md:738`; `docs/adr/ADR-038a-vertical-policy-subject.review-backend-r15.md:46`) | Nothing may proceed on it; its non-existence is load-bearing for D6 | A product ruling (or a new ADR-038-family amendment) entered against the ADR-038 lane — never against this file |

## References

- [ADR-041 — Tenant admin journey transport](ADR-041-tenant-admin-journey-transport.md) — the carrier: D1 `:43`, D2 `:49`, D3 `:55`, D4 `:73`, D5 `:91`, D6 `:101`, D7 `:109`, D9 `:121` (`settings` step binding `:140`), D10 `:157`, D11 `:173`, D12 `:192`, Status `accepted` (`:5`). **Cited byte-identical; never edited.**
- [ADR-008a — Connect adoption for the tenant→provider money leg](ADR-008a-connect-adoption-tenant-marketplace.md) — D1 `:54-56`, D2 `:58-62`, D3 `:64-70`, D5 `:76-78`, D7 scope fence `:84-86`; Status `accepted`; the custody boundary D2 of this file rests on. Cited, never edited.
- [ADR-029 — Settlement merchant of record](ADR-029-settlement-merchant-of-record.md) — D1 `:166` (two-MoR legs; the tenant is MoR on the B2C leg, including the booking fee), I1 `:174`. Status `accepted`. Cited.
- [ADR-012 — Premium feature gating (entitlement matrices)](ADR-012-premium-feature-gating.md) — D4 `:81-83`, D6 `:89-91`, D7.2 `catalog_attestation` `:126`, D7.5 `:137`, D7.1 `recording_gb` `:107`; Enforcement-surfaces mask-only row `:164`. Status `accepted`. Cited, never edited — the sole economics seat (D4 of this file).
- [ADR-038 — Vertical-policy subject](ADR-038-vertical-policy-subject.md) — points 5/7/8: `:738`, `:742`, `:744`; `:775` (door rule), `:781` (promotion explicitly out of scope). Status `accepted`. Cited, never edited.
- [ADR-038a — independents bookable, ind_ schema retired, orgs table introduced](ADR-038a-vertical-policy-subject.review-backend-r15.md) — D5 `:46`, D7 sentinel mapping `:50-54`, D8 `:56`; Status `accepted` (user, 2026-11-06). Cited, never edited.
- [ADR-043 — Minor safeguarding mode](ADR-043-minor-safeguarding-mode.md) — D-2 `:298` (retention/erasure lane named by Deferred D-C of this file). Status `reviewed`. Cited.
- [ADR-007 — Booking scheduling engine](ADR-007-booking-scheduling-engine.md) — §5.3 `:525-539`; §8.5 `:738-752`. Cited.
- [ADR-039 — Client-journey transport](ADR-039-client-journey-booking-slots-transport.md) — sibling carrier precedent; cited, not re-read or re-derived here.
- [TKT-362 — this ADR's linked ticket](../tickets/TKT-362-tenant-configuration-settings-adr.md) — user direction verbatim, scope, ACs; Status `open`.
- [TKT-145 — booking-config authz (writer matrix)](../tickets/TKT-145-booking-config-authz.md) — S2 `:71`, S3 `:72`, writable-key list `:124-128`; Status `done`.
- [TKT-317 — Orgs schema carrier](../tickets/TKT-317-orgs-schema-carrier.md) — the landed carrier for the orgs/sentinel/FK trio this file cites; Status `done`.
- [TKT-316 — Tenant-admin onboard mockup family](../tickets/TKT-316-tenant-admin-onboard-mockup-family.md) — family owner of the UI surfaces for the D4 toggle and the D6 display; Status `open`. Its fee children [TKT-316e](../tickets/TKT-316e-tenant-admin-booking-fee-stub.md) (`draft`) and [TKT-316f](../tickets/TKT-316f-booking-fee-schema-and-live.md) (`draft`) exist as draft build lanes; **this ADR does not adopt, authorize, or unblock either**, and the D-A row above still governs before any of them may carry a live fee.
- `apps/core/internal/models/orgs.go` — the landed orgs carrier (`IsOrgAsTenant` `:84-96`, `ResolveOrgTenantSchema` `:99-118`, `OrgsChecks` `:51-54`).
- `apps/core/internal/bookingconfig/allowlist.go` — `writableOrgPolicies` `:34-39`.
- `apps/core/migrations/000020_availability_ddl.up.sql` — `org_booking_policies` `:121-130`; `apps/core/internal/models/availability.go` — struct `:107-121`.
- `docs/architecture/schema-erd.md` — `tenant_org_booking_policies` `:356-364`; `tenant_orgs` `:365-370`; FK relation `:467`.

## Review rubric

| Criterion | Grade | The finding that sets it |
| --- | --- | --- |
| **A — Context** | — | NOT YET GRADED — both halves owe full re-reads |
| **B — Goal** | — | NOT YET GRADED |
| **C — Substance** | — | NOT YET GRADED |
| **D — Alternatives** | — | NOT YET GRADED |
| **E — Deferred** | — | NOT YET GRADED |
| **F — Exposure** | — | NOT YET GRADED |

**Halves and the overall grade:** none graded — `security` and `backend-lead` both owe full re-reads; house floor `B−`; acceptance is the user's alone.

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| --- | --- | --- | --- |
| 2026-11-13 | — | **NOT YET REVIEWED — both halves owe full re-reads (security + backend-lead), house floor `B−`** | No verdict exists. The author may not review its own ADR. Acceptance is the user's alone. |

Append one row per review round. `Status: reviewed` requires ACCEPT rows; `Status: accepted` is the user's act and nothing else.

## Decision log (append-only)

Record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row naming what it replaces.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-11-13 | **CUT — lettered sibling ADR-041a of accepted ADR-041; pins the five 2026-11-13 tenant-configuration axes (payout release policy shape; booking fee class; recording-storage toggle surface; booking/cancellation windows cited; org-as-tenant class read-only). `Status` = `proposed`; acceptance is the user's alone.** | User direction 2026-11-13 (TKT-362, verbatim quoted in Purpose): the five axes are tenant-journey settings exactly ADR-041's lane; the lettered sibling is the corpus form that preserves ADR-041's accepted text and review record while carrying a new axis set; ADR-041 is cited byte-identical and never widens; every axis pins only what the user ruled, defers everything else with owner+trigger, and refuses economics, pricing, amounts, schedules, new vocabulary and re-class flows outright | Amending ADR-041 in place (rejected: accepted artifact; would fork its review record — ADR-041 D13's in-place ruling binds D13 only); baking the axes into a journey build ticket (rejected: rules drift at build time; the settings must fail closed at the seam); a "settings mega ADR" restructure of ADR-041 (rejected: different subject, different owner class, and an edit of an accepted artifact); deferring the axes as one row in ADR-041's Deferred (rejected: a settings surface with no rulings is worse than none — the journey would invent them) |
