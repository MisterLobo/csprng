# Tenant Admin Onboard — Flow Spec

Design-only spec for the tenant-admin onboard flow. Ticket: [TKT-311](../../tickets/TKT-311-tenant-admin-onboard-mockups.md).
Mockups: this directory, `tenant-admin-onboard-*.html`. No production code; the build is a follow-up frontend ticket.

## Actors and perimeter

|            | B1 wizard (existing)                                                         | Tenant-admin onboard (this design)                                                                      |
| ---------- | ---------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| Actor      | Founder = first-admin = `b1.platform_admin` person                           | Tenant admin, `b2.org_admin`, tenant-scoped session                                                     |
| Auth       | Bootstrap credential (`getBootstrapCredential` bearer)                       | Tenant session cookie on the tenant origin                                                              |
| Enrollment | Closed set, manual CLI grant (`admin b1 grant`, TKT-082); no public B1 pages | Invite accept at `/accept/invite` creates the session                                                   |
| Paths      | `apps/admin` `/onboarding/*`                                                 | New tenant-origin surface (route name TBD by the build ticket; must NOT reuse `/onboarding/*`)          |
| Gating     | Bootstrap-credential logic in each step                                      | Session-gated like `/settings` + `/provisioning` (`apps/admin/src/middleware.ts:39`, redirect at 67–73) |

The bootstrap credential never appears in this flow. The welcome mockup carries the contrast callout naming it as B1/founder-only.

## Flow

```
B1 wizard (bootstrap)            accept/invite (existing)          this flow (tenant session)
─────────────────────            ──────────────────────            ─────────────────────────
organization/team/billing ──►    session created ──►              welcome ──► organization
provisioner completes             tenant lands at                  ──► team ──► billing
tenant = active                   /settings/tenant                 ──► settings ──► complete
                                                                      │
                                                    continuation: /settings/tenant (getTenant/patchTenant)
                                                    status: /provisioning/status
```

Each page may be skipped; pre-configured values persist as confirmed-as-is. Completion records confirms vs overrides against the tenant session.

## Per-page fields

### 1. Welcome (`tenant-admin-onboard-welcome.html`)

| Field                                                     | Source                                                            |
| --------------------------------------------------------- | ----------------------------------------------------------------- |
| Tenant slug, org name, industry, plan, timezone, currency | Pre-configured (B1 wizard), shown read-only as the starting point |
| Remaining-steps checklist                                 | Derived (session + wizard state)                                  |

### 2. Organization (`tenant-admin-onboard-organization.html`)

| Field             | Source                                                |
| ----------------- | ----------------------------------------------------- |
| Organization name | Pre-configured; tenant admin may override             |
| Industry          | Pre-configured; tenant admin may override             |
| Tenant slug       | Locked — only the founder renames it in the B1 wizard |

### 3. Team (`tenant-admin-onboard-team.html`)

| Field                                                   | Source                                               |
| ------------------------------------------------------- | ---------------------------------------------------- |
| Existing members (founder/admin, providers)             | Pre-configured (wizard + prior accepts)              |
| Invitee email + role (`b2.org_member` / `b2.org_admin`) | Tenant-supplied; invitee accepts at `/accept/invite` |

### 4. Billing (`tenant-admin-onboard-billing.html`)

| Field                      | Source                                                                                                                                        |
| -------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| Plan (Free/Pro/Enterprise) | Pre-configured (wizard selection); tenant admin confirms or changes; effective next cycle                                                     |
| Card/payment details       | Out of scope — no payment interface exists in the referenced surfaces; the build ticket must name its owner before any card field is designed |

### 5. Settings (`tenant-admin-onboard-settings.html`)

| Field    | Source                                |
| -------- | ------------------------------------- |
| Timezone | Pre-configured; confirm/override      |
| Currency | Pre-configured; confirm/override      |
| Website  | Tenant-supplied (wizard leaves blank) |

Continuation contract (owned by TKT-277d, not this ticket): `getTenant(slug)` / `patchTenant(slug, { timezone?, currency?, website? })`, same fields the existing `/settings/tenant` page edits.

### 6. Complete (`tenant-admin-onboard-complete.html`)

Summary of confirmed vs overridden vs outstanding, then handoff to the tenant dashboard. Outstanding items (e.g. missing website) link to `/settings/tenant`.

## Session/origin perimeter

- Tenant origin only; tenant session cookie required. Without it, the middleware redirects to `/accept/invite` (same rule as `/settings`, `/provisioning`).
- No cross-tenant visibility: every field is scoped to the session's tenant.
- No bootstrap credential is requested, accepted, or stored on any page in this flow.

## AC mapping (spec → TKT-311)

| Spec section                               | Ticket AC                                            |
| ------------------------------------------ | ---------------------------------------------------- |
| Perimeter table + welcome contrast callout | AC5 (bootstrap appears only in the welcome contrast) |
| Flow + per-page presence                   | AC3 (six mockups), AC4 (design-only footer)          |
| Refs to the ticket on every page           | AC6                                                  |
| This spec file + ticket file structure     | AC1, AC2                                             |
| Index row                                  | AC8                                                  |
| No `apps/` paths in the landing commit     | AC7                                                  |
| Doc-integrity gate green                   | AC9                                                  |

## Handoffs for the build ticket

1. Route name for the tenant-admin onboard surface (must not be `/onboarding/*`).
2. Payment-capture owner if card fields are ever designed (billing page currently excludes them).
3. Whether the summary on Complete is persisted server-side or derived (this design records confirms/overrides against the session; the build owns the mechanism).

## Integrations extension (TKT-312, 2026-11-05)

Added by [TKT-312](../../tickets/TKT-312-tenant-admin-integrations-mockups.md) — by addition only; the six pages above are unchanged. Four new pages, same family style, same perimeter (all `b2.org_admin`, tenant session, tenant origin; secrets masked, never plaintext):

- `tenant-admin-onboard-integrations.html` — index listing integrations with connected/not-connected status.
- `tenant-admin-onboard-integrations-stripe.html` — Stripe config: test/live mode, masked connected account + keys, webhook endpoint URL + masked signing secret, deposit/capture settings, payout/settlement, connect/disconnect + test-webhook mock buttons.
- `tenant-admin-onboard-integrations-calendar.html` — Calendar config: Google/Apple/Outlook Add to Calendar toggles, availability sync settings, public calendar visibility, timezone.
- `tenant-admin-onboard-integrations-generic.html` — generic/other slot pattern (email/SMTP and analytics shown as pattern examples), every undecided item marked VERIFY.

Corpus grounding (file:line; anything not cited here is VERIFY):

| Claim                                                                                                        | Source                                                                                    |
| ------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------- |
| Stripe is the ONLY adopted payment provider; Paddle/Lightning/Kill Bill rejected                             | `docs/adr/ADR-008-payment-provider.md:8,27,41-52`                                         |
| Deposit = PaymentIntent `capture_method: manual`; refunds via cancellation saga; PCI scope on Stripe         | `docs/adr/ADR-008-payment-provider.md:45-52`                                              |
| Payment providers exempt from self-hosted requirement                                                        | `docs/architecture/license-policy.md:194` — also `docs/adr/ADR-008-payment-provider.md:8` |
| PENDING → HELD on `charge.succeeded`; 48h confirmation; full refund on RELEASED/EXPIRED                      | `docs/adr/ADR-007-booking-scheduling-engine.md:170,174-175,189`                           |
| Port dev-fake mirrors Stripe-testmode semantics; 4 ops + webhook ingress verify-first                        | `docs/tickets/TKT-156a-payment-port-devfake.md:13,22,34`                                  |
| Manual-capture PaymentIntents, refunds, payouts, signature-verified webhook with persistent `event.id` dedup | `docs/tickets/TKT-156b-stripe-adapter-live.md:13,25-28,39`                                |
| Live keys rotated into platform secret store at cutover (TKT-156c-owned)                                     | `docs/tickets/TKT-156c-cutover-decommission.md:13,22`                                     |
| Add to Calendar Google/Apple/Outlook                                                                         | `docs/design/wireframes.md:540`                                                           |
| Slots preview: public availability only, no personal data                                                    | `docs/design/wireframes.md:174`                                                           |
| Calendar/bookings list is the consumer bookings surface; slots are the provider calendar surface             | `docs/tickets/TKT-307-calendar-bookings-list.md:16,20`                                    |

Pre-configured (B1/platform) vs tenant-admin supplied split per page: Stripe mode = pre-configured (test), account/keys/webhook/capture/payout = tenant-supplied (masked); Calendar Add-to-Calendar toggles = tenant-supplied, sync source + public-slots-only visibility + timezone = pre-configured (timezone from the TKT-311 settings contract); generic page = pattern only, provider undecided (VERIFY). Live Stripe mode and any real provider selection for the generic slot belong to TKT-156c / a future provider ticket respectively — this design fixes neither.

## Branding + stubs extension (TKT-313, 2026-11-05)

Added by [TKT-313](../../tickets/TKT-313-tenant-admin-branding-stubs-mockups.md) — by addition only; the TKT-311 six pages and TKT-312 four pages above are unchanged. Five new pages, same family style, same perimeter (all `b2.org_admin`, tenant session, tenant origin):

- `tenant-admin-onboard-branding.html` — tenant logo: mock file input (no real upload), accepted formats PNG/SVG, suggested sizes 256×256 primary / 64×64 small, static preview, platform placeholder default (pre-configured) until supplied; brand colors (primary/secondary, tenant-supplied; platform palette as pre-configured fallback).
- `tenant-admin-onboard-certifications.html` — certification badges/list (SOC2, HIPAA rows) with verified vs unverified states; unverified claims are hidden from public surfaces. Verification mechanism, claimable set, and expiry/renewal are VERIFY (corpus silent beyond customer-dependence).
- `tenant-admin-onboard-public-directory.html` — explicit opt-in toggle, default off; private vs public visibility; pre-consent public data is blind-indexed only (aggregate reviews/ratings/availability), no PII until mutual consent / confirmed booking.
- `tenant-admin-onboard-consent.html` — STUB (not implemented): consent receipt list, grant/revoke placeholders (buttons disabled), per-artifact scope. Revocation handling is ADR-001-owned, not designed here.
- `tenant-admin-onboard-dashboard.html` — STUB (placeholder cards only): bookings summary, anonymized earnings, read-only system health. No real metrics; no numbers invented.

Corpus grounding (file:line; anything not cited here is VERIFY):

| Claim                                                                                       | Source                                                                                             |
| ------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| Pro tier offers custom branding / own logo and colors                                       | `docs/design/tenant-admin-onboard/tenant-admin-onboard-billing.html` (plan select + Branding step) |
| Compliance certifications (SOC2, HIPAA) are customer-dependent                              | `docs/architecture/single-tenant-deployment.md` (compliance row)                                   |
| Opt-in storage applies to L1 artifacts (recordings, transcripts, AI prompts) once consented | `docs/architecture/tenancy-data.md` (§5 opt-in storage)                                            |
| Disclosure of session content only by explicit client consent; per-artifact receipts        | `docs/architecture/tenancy-data.md` (§8 Disclosure and consent)                                    |
| Multi-party consent / revocation deferred to ADR-001                                        | `docs/architecture/tenancy-data.md` (§8 footer)                                                    |
| Pre-consent public data is blind-indexed, no PII until both parties consent to a booking    | `docs/design/wireframes.md` (search-first + provider-profile pre-consent)                          |
| Dashboard earnings anonymized; exact figures on payout page                                 | `docs/design/wireframes.md` (earnings privacy rows)                                                |
| System health is a read-only status dashboard; no tenant data accessed                      | `docs/design/wireframes.md` (system-health row)                                                    |

Pre-configured (B1/platform) vs tenant-admin supplied split per page: branding logo placeholder + platform palette = pre-configured, logo file + brand colors = tenant-supplied; certifications = tenant-supplied claims with platform-defined verification (VERIFY); directory opt-in = tenant-supplied, default off, pre-consent data rules = pre-configured; consent/dashboard stubs = no live data, placeholder only. The build of these pages is a follow-up frontend ticket; certification verification and consent/revocation behavior belong to future compliance/ADR-001 tickets — this design fixes neither.

## Dummy dashboard extension (TKT-314, 2026-11-05)

Added by [TKT-314](../../tickets/TKT-314-tenant-admin-dashboard-dummy-mockup.md) — by addition only; the TKT-311 six pages, TKT-312 four pages, and TKT-313 five pages (including this dashboard's stub origin) are unchanged, and no TKT-313 AC or Decision-log row is rewritten. The dashboard page `tenant-admin-onboard-dashboard.html` is redesigned in place from placeholder cards into a realistic-looking dummy dashboard visual mockup: dark sidebar + topbar chrome built on the family's unchanged inline-CSS tokens, 4 KPI cards, 3 pure-SVG charts (bookings-by-day bars, weekly-trend area, booking-status donut), an upcoming-bookings table with status chips, a recent-activity list, progress bars, and the read-only system-health card.

Zero functionality is the load-bearing rule: no JS, no `fetch`, no external assets; every link is `href="#"`, every button `disabled`, every input readonly/disabled. All sample values are invented mock data, labeled three ways — an HTML `MOCK DATA` comment in the page source, a visible "Mock data" note, and a top "Dummy dashboard — no functionality" banner — so the page cannot be mistaken for a live surface. Earnings remain anonymized (placeholder amount, exact figures on the payout page per the wireframes earnings-privacy rule); the anonymization and read-only-health rules from TKT-313 stand, only the stub _presentation_ is superseded. The build of a live dashboard is a follow-up frontend ticket; this design fixes no data source, endpoint, or chart contract.

## Family / ticket map (parent TKT-316, 2026-11-05)

Added by [TKT-316](../../tickets/TKT-316-tenant-admin-onboard-mockup-family.md) — by addition only; every section above is unchanged. The tenant-admin onboard mockup family (the 15 `tenant-admin-onboard-*.html` pages in this directory plus this spec) is governed by ONE parent ticket, TKT-316, decomposed into four page-slice child tickets:

| Slice | Child ticket                                                            | Pages                                                                                                                                                                                                                                                               |
| ----- | ----------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1     | [TKT-311](../../tickets/TKT-311-tenant-admin-onboard-mockups.md)        | `tenant-admin-onboard-welcome.html`, `tenant-admin-onboard-organization.html`, `tenant-admin-onboard-team.html`, `tenant-admin-onboard-billing.html`, `tenant-admin-onboard-settings.html`, `tenant-admin-onboard-complete.html` + this spec (created)              |
| 2     | [TKT-312](../../tickets/TKT-312-tenant-admin-integrations-mockups.md)   | `tenant-admin-onboard-integrations.html`, `tenant-admin-onboard-integrations-stripe.html`, `tenant-admin-onboard-integrations-calendar.html`, `tenant-admin-onboard-integrations-generic.html` + Integrations extension section above                               |
| 3     | [TKT-313](../../tickets/TKT-313-tenant-admin-branding-stubs-mockups.md) | `tenant-admin-onboard-branding.html`, `tenant-admin-onboard-certifications.html`, `tenant-admin-onboard-public-directory.html`, `tenant-admin-onboard-consent.html`, `tenant-admin-onboard-dashboard.html` (stub origin) + Branding + stubs extension section above |
| 4     | [TKT-314](../../tickets/TKT-314-tenant-admin-dashboard-dummy-mockup.md) | `tenant-admin-onboard-dashboard.html` redesigned in place + Dummy dashboard extension section above                                                                                                                                                                 |

The four children were originally cut as four top-level tickets; the user correction of 2026-11-05 restructured them into this parent + slice decomposition (see the TKT-316 Decision log for why the children keep their landed filenames instead of the lettered subticket convention). Each child was re-parented by one appended Decision-log row; no child AC, row, or Status changed, and no file was renamed.

**Future additions:** a new page in this family extends parent TKT-316 — cut as a new child slice of TKT-316 (or inside an existing slice) with its own ACs and one index row in `docs/tickets/README.md`, and record the new slice in the TKT-316 decomposition table. Never cut a new top-level ticket for a family page, and never append ACs to a child whose count-based ACs a new file would falsify.

## Build-slice map (build children of TKT-316, 2026-11-05)

Added by the build-slice cut of 2026-11-05 — by addition only; every section above is unchanged. The mockup family governed by [TKT-316](../../tickets/TKT-316-tenant-admin-onboard-mockup-family.md) now has four BUILD child slices, mirroring the mockup decomposition 1:1. Each build ticket names TKT-316 as parent and its mockup slice(s) as source; production surface is `apps/admin` (tenant origin, tenant-session gate at `/tenant-onboard`, frozen tenant-journey client against `apps/ops` — no new contract invented by any slice):

| Build slice                           | Child ticket                                                                     | Mockup source                                                                                                                                                                                 | Production surface                                                                                                                                          | Boundary in one line                                                                                                                                                                              |
| ------------------------------------- | -------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A — core pages                        | [TKT-316a](../../tickets/TKT-316a-tenant-admin-onboard-core-build.md)            | [TKT-311](../../tickets/TKT-311-tenant-admin-onboard-mockups.md) (welcome/organization/team/billing/settings/complete)                                                                        | `apps/admin/src/app/tenant-onboard/{welcome,organization,team,billing,settings,complete}/page.tsx` + `/tenant-onboard` added to the middleware session gate | Real reads/writes via `getTenant`/`patchTenant`/`listInvitations`/`createInvitation`/`getStatus`; roster, card fields, and `createTenant`/`completeTenant` stubbed or not called                  |
| B — integrations                      | [TKT-316b](../../tickets/TKT-316b-tenant-admin-integrations-build.md)            | [TKT-312](../../tickets/TKT-312-tenant-admin-integrations-mockups.md) (index/Stripe/Calendar/generic)                                                                                         | `apps/admin/src/app/tenant-onboard/integrations/{page,stripe,calendar,generic}.tsx`                                                                         | Config UI only: secrets masked (`type="password"`), never persisted or sent; webhook URL displayed from `opsBase()`; zero fetch; backend wiring out of scope (TKT-156b/c)                         |
| C — branding/certifications/directory | [TKT-316c](../../tickets/TKT-316c-tenant-admin-branding-cert-directory-build.md) | [TKT-313](../../tickets/TKT-313-tenant-admin-branding-stubs-mockups.md) (branding/certifications/public-directory)                                                                            | `apps/admin/src/app/tenant-onboard/{branding,certifications,public-directory}/page.tsx`                                                                     | Logo mock upload → client-side preview only (no upload backend exists); certifications verify-marked, unverified hidden publicly; directory opt-in default off; nothing persisted                 |
| D — consent + dashboard               | [TKT-316d](../../tickets/TKT-316d-tenant-admin-consent-dashboard-build.md)       | [TKT-313](../../tickets/TKT-313-tenant-admin-branding-stubs-mockups.md) (consent/dashboard stubs) + [TKT-314](../../tickets/TKT-314-tenant-admin-dashboard-dummy-mockup.md) (dummy dashboard) | `apps/admin/src/app/tenant-onboard/{consent,dashboard}/page.tsx`                                                                                            | Consent receipts stub, grant/revoke disabled (ADR-001 owns revocation); dashboard = dummy visual as real page shell, static `MOCK_DATA` labeled three ways, earnings anonymized, no backend fetch |

Shared build rules (each ticket carries its own per-interface boundary table): tenant origin only; bootstrap credential never requested; backend-absent errors render honestly (no fabricated success); a service with no API is stubbed and labeled, never mocked as real. New build work in this family is cut as a further child slice of TKT-316, never as a new top-level ticket.

## PassKey stub extension (2026-11-25, TKT-316ab)

Added by [TKT-316ab](../../tickets/TKT-316ab-fa-lane-phase-2-steps.md) — by addition only; every section above is unchanged. One new design-only mockup, `tenant-admin-onboard-passkey.html`, is the FA-lane PassKey step: a sibling to `settings` immediately before `complete` in the FA onboarding walk. User ruling 2026-11-25: PassKey auth is for **all actors**; this case is the FA lane (tenant admin / staff, `b2.org_admin`). Stub only — no production page, no dispatch, no wire, no credential, no enrollment mechanics.

**Scope statements (explicit):** FA staff only · sibling to `settings` before `complete` · stub / no wire / no credential / no enrollment mechanics · no provider-journey byte · no `/onboarding/*` byte · no gateway byte.

Corpus grounding (file:line; anything not cited here is VERIFY):

| Claim                                                                                                                                                                                                                                                                                               | Source                                                                                                                                                                                          |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| PassKey auth applies to all actors; this mockup is the FA (tenant admin / tenant staff) case, not a provider-journey case                                                                                                                                                                           | User ruling 2026-11-25, recorded in `docs/sessions/2026-11-25.md` (appended PassKey stub section); FA-only render rule `docs/tickets/TKT-316ab-fa-lane-phase-2-steps.md:23,26`                  |
| TKT-316ab is the FA-lane home for Phase-2-only steps; its R10/AC8 are the named home for this PassKey stub (the owning ticket lane landed the by-addition R10/AC8 ruling at commit `2a9e1bad`; the earlier VERIFY note was stale and is corrected here by addition, the table row itself preserved) | User ruling 2026-11-25 (`docs/sessions/2026-11-25.md`); `docs/tickets/TKT-316ab-fa-lane-phase-2-steps.md:8,19,23,26`                                                                            |
| FA perimeter: tenant origin, `b2.org_admin` / tenant staff, tenant-session gated; bootstrap credential never appears; no byte at `/onboarding/*`, the frozen web lane or the gateway oracle                                                                                                         | `docs/tickets/TKT-316ab-fa-lane-phase-2-steps.md:23,26,41,52-54`; this spec `:6-16,78-82`                                                                                                       |
| Walk position: `settings → passkey → complete`, inserted between the existing Settings and Complete steps                                                                                                                                                                                           | This spec `:64-76` (§5 Settings, §6 Complete); `docs/design/tenant-admin-onboard/tenant-admin-onboard-settings.html:367-372` (step sequence); user ruling 2026-11-25                            |
| Passkey-first with OPAQUE fallback; dual credential under one `sub`; `rpId` fixed day one; generic errors; recovery-kit gate; step-up linking; UV floor and attestation expectation, with attestation expectations / UV posture values / fallback-and-linking detail left OPEN                      | ADR-017 `docs/adr/ADR-017-auth-constructions.md:3,63-66` (accepted)                                                                                                                             |
| PRF-salt capability is a distinct non-blocking probe; a non-PRF-salt passkey stays a first-class phishing-resistant factor; `no silent downgrade` forbids emulated or server-known/stored salt and excluded factors; no `sub` fork and no re-encryption                                             | ADR-017a `docs/adr/ADR-017a-passkey-prf-salt-policy.md:4,7,35-43` (accepted)                                                                                                                    |
| The passkey design spec is non-binding, is owned by TKT-388, and names the three OPEN values without deciding them                                                                                                                                                                                  | `docs/tickets/TKT-388-passkey-passwordless-auth-design-spec.md:8,16,57-60,86-122`; `docs/architecture/passkey-passwordless-auth.md` (design/spec-only)                                          |
| Device-matrix report and recovery-kit flow review gate ADR-017 §6's OPEN values; the evidence ticket is still draft                                                                                                                                                                                 | `docs/tickets/TKT-242-passkey-device-matrix-recovery.md:6,13-15,19,58-64`; ADR-017a `:76`                                                                                                       |
| “Coming soon” passkey stub posture (login/register) is an accepted TKT-045 precedent                                                                                                                                                                                                                | `docs/tickets/TKT-045-auth-login-pages.md:5,39,64` (done)                                                                                                                                       |
| Stub presentation discipline: disabled controls, mock-data labeling, design-only footer, unchanged family inline-CSS tokens                                                                                                                                                                         | `docs/design/tenant-admin-onboard/tenant-admin-onboard-consent.html:380-431,443-446`; `docs/design/tenant-admin-onboard/tenant-admin-onboard-settings.html:10-27,452-465`; this spec `:153-157` |
| No dispatch before the user's word; the stub is a design artifact, not a build                                                                                                                                                                                                                      | `docs/tickets/TKT-316ab-fa-lane-phase-2-steps.md:28`; this spec `:4`; user ruling 2026-11-25                                                                                                    |

No value is invented: no attestation expectation, UV posture, PRF-salt result, `rpId`, credential byte, real device identifier or secret is rendered. The two device rows are illustrative labels only and carry no real metadata. Real enrollment belongs to a future dispatched lane gated on ADR-017 §6's OPEN values, the TKT-242 evidence gate and the TKT-388 design spec; this extension fixes no route contract, endpoint or mechanic.

VERIFY (uncited): the future FA route slug for this step; whether the step is skippable at `/complete`; final device-label copy; the owner and trigger of any real-enrollment dispatch; whether a real device list exists at all. None is fixed by the cited sources above.
