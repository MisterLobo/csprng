# Ticket: Auth/login pages — design and mockups

- **Type:** feature
- **Tags:** frontend, ux, security
- **Status:** done
- **Responsible agent:** frontend-lead
- **Created:** 2026-09-07
- **Linked sessions:** (none yet)

## Goal

Six auth-page mockups (HTML, inline CSS, purple-gradient style matching `docs/design/onboarding/`) that embody privacy-first UX per `docs/design/privacy-ux.md`, align with the OPAQUE-first auth architecture in `docs/architecture/auth.md`, respect tenant-isolation invariants from ADR-011, and cover all flows from unauthenticated landing to post-invite profile completion.

## Background / context

- **Auth architecture:** `docs/architecture/auth.md` defines OPAQUE-first, passkeys-next, core-minted JWTs. Day-one invariants include: stable opaque `sub`, stable `rpId`, short access TTL, refresh rotation with reuse detection, exchange-time revocation, no break-glass. Auth pages must reflect those flows accurately.
- **Tenant isolation:** ADR-011 defines tenant lifecycle states (provisioning → active → suspended → deleted). Provider invite accept (`#5`) is a tenant-scoped flow: a provider accepting an invite from an `active` tenant admin joins that tenant's schema. SSO/SAML (`#6`) is also tenant-scoped — the tenant's IdP (Keycloak or equivalent) issues assertions scoped to the tenant namespace.
- **Privacy UX:** `docs/design/privacy-ux.md` §§2–3 governs auth UX. Key mandates: OPAQUE login shows "Preparing secure login..."; generic error messages (no "account exists" hints); no "email sent" confirmation on forgot-password; passkey as prominent option where OPAQUE WASM is unavailable.
- **Existing style:** `docs/design/onboarding/*.html` establishes the visual language: `linear-gradient(135deg, #667eea 0%, #764ba2 100%)` purple header, white card, `#f5f5f5` background, 16px border-radius, 8px input radius, system-font stack. Mockups must match this exactly.
- **Prior work:** TKT-044 (onboarding UX mockups) produced tenant-step pages with the same style. TKT-009 (auth design) is the architecture source of truth.

## Scope

- In scope:
  - Six HTML mockups in `docs/design/auth/`:
    1. `login.html` — email/password + OAuth (Google, GitHub, Microsoft) + "remember me" + forgot-password link
    2. `register.html` — email/password + OAuth + name + role selection (Client / Provider) + terms
    3. `forgot-password.html` — email input, generic "if account exists, instructions sent" message
    4. `reset-password.html` — new-password + confirm + token-in-URL, OPAQUE ceremony
    5. `provider-invite-accept.html` — org context banner, accept/decline, existing account prompt
    6. `sso-login.html` — enterprise SAML/OIDC redirect page with tenant context
  - Each mockup: inline CSS matching the purple-gradient style, responsive (≤480px mobile), accessible (ARIA labels, focus order, screen-reader announcements per privacy-ux §10)
  - Privacy context banners on invite/SSO pages (per privacy-ux §2)
  - OPAQUE loading state on password-based flows ("Preparing secure login..." spinner)
  - Generic error states that don't leak account existence
- Out of scope / non-goals:
  - Any actual frontend app code (React, Next.js, etc.) — mockups only
  - Backend API contracts (deferred to backend-lead API design)
  - Passkey enrollment UI (P1 concern; can be stubbed with "Passkey coming soon" placeholder)
  - Keycloak or any IdP deployment (P2; sso-login shows the redirect UX only)
  - Actual token handling, session storage, or JWT minting
  - i18n (English only for v1)

## Plan

1. **Review:** frontend-lead reads `docs/architecture/auth.md` (OPAQUE flows), `docs/design/privacy-ux.md` (auth UX rules), `docs/design/onboarding/client-signup.html` (style reference), `docs/design/onboarding/provider-invite.html` (org-context pattern), and ADR-011 §§1–5 (tenant provisioning states relevant to invite/SSO flows).
2. **Page authoring:** Create `docs/design/auth/` directory and six HTML mockups. Each page is self-contained with inline CSS. Author in this order (flows are sequential for users; mockups can be reviewed in any order):
   - `login.html` — foundational; all other pages link back to it
   - `register.html` — extends login style; role-selection widget
   - `forgot-password.html` — minimal; generic success message
   - `reset-password.html` — token-in-URL pattern; OPAQUE ceremony UX
   - `provider-invite-accept.html` — org context from invite link; accept/decline
   - `sso-login.html` — tenant-scoped SSO entry; IdP redirect prompt
3. **Review:** frontend-qa reviews for a11y (keyboard nav, ARIA, screen-reader), privacy-ux compliance (generic errors, no account enumeration, OPAQUE loading states), and style consistency (purple gradient, spacing, typography).
4. **Fixes:** frontend-lead addresses review comments.
5. **Verification:** frontend-lead confirms all six files exist, inline CSS matches style guide, responsive breakpoint works at 480px, and ARIA labels present on all interactive elements.
6. **Done:** frontend-lead commits with `Refs: TKT-045`, updates tickets index.

## Decision log (reasoning required)

| Date       | Decision                                                                                        | Reasoning                                                                                                                              | Alternatives rejected (and why)                                                                                          |
| ---------- | ----------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-07 | Six separate HTML files instead of one SPA shell                                                | Each page is a distinct UX moment; separate files allow parallel review and independent iteration without build tooling                | Single SPA shell (rejected: adds React/Next.js dependency before architecture 확정; mockups must be viewable standalone) |
| 2026-09-07 | Passkey stubbed as "coming soon" on login/register                                              | Passkeys are P1 per auth.md §3; designing P1 UI in a P0 ticket violates phase boundaries                                               | Full passkey enrollment UI now (rejected: P1, out of scope)                                                              |
| 2026-09-07 | Forgot-password shows generic "if account exists, instructions sent" (no separate success/fail) | Per privacy-ux §2 auth errors: "no 'email sent' on forgot password — would reveal if account exists"                                   | Separate success/fail states (rejected: violates privacy-ux generic-error rule)                                          |
| 2026-09-07 | Provider invite uses org-context banner (not a separate login)                                  | ADR-011 tenant invite flow sends user directly to invite-accept page with org context; requiring login first breaks the invite flow UX | Separate invite-login then invite-accept (rejected: adds an unnecessary auth round-trip before invite acceptance)        |
| 2026-07-07 | SSO login page shows tenant context and IdP redirect UX only                                    | Backend SSO/SAML wiring is P2 per auth.md §4; the page shows the UX before redirect, not the IdP itself                                | Full SAML/OIDC implementation (rejected: P2, out of scope)                                                               |
| 2026-09-07 | OPAQUE "Preparing secure login..." loading state on password forms                              | Per privacy-ux §2 OPAQUE UX: explains extra round-trip; sets expectation that crypto is happening client-side                          | Immediate form submission with spinner (rejected: doesn't communicate the privacy-preserving nature of the auth)         |

## Acceptance criteria

- [x] `docs/design/auth/login.html` exists with: email/password fields, Google/GitHub/Microsoft OAuth buttons, "Remember me" checkbox, "Forgot password?" link, "Create account" link, OPAQUE loading state on submit, purple-gradient header matching onboarding style, responsive at ≤480px
- [x] `docs/design/auth/register.html` exists with: OAuth buttons, full-name + email + password fields, Client/Provider role radio selection, terms checkbox, purple-gradient header, "Sign in" link, responsive at ≤480px
- [x] `docs/design/auth/forgot-password.html` exists with: email field, single generic submit button, generic "if account exists, instructions sent" message (no separate success/fail UI), no account-existence hint
- [x] `docs/design/auth/reset-password.html` exists with: new-password + confirm fields, OPAQUE "Preparing secure login..." loading state on submit, token-in-URL pattern reflected in page title/heading, purple-gradient header
- [x] `docs/design/auth/provider-invite-accept.html` exists with: org context banner (tenant name, role badge, branding), accept/decline buttons, "Sign in" link for existing accounts, privacy context banner per privacy-ux §2, responsive at ≤480px
- [x] `docs/design/auth/sso-login.html` exists with: tenant context (tenant name, logo placeholder), "Continue with [Tenant SSO]" button, standard login fallback link, privacy context banner, SAML/OIDC redirect UX (no actual IdP), responsive at ≤480px
- [x] All six pages use inline CSS with `linear-gradient(135deg, #667eea 0%, #764ba2 100%)` header, `#f5f5f5` background, 16px card border-radius, 8px input radius, system-font stack
- [x] All interactive elements have ARIA labels; focus order is logical; screen-reader text announced for loading/error states
- [x] No page leaks account existence (generic errors everywhere, no "email not found" or "account created" on forgot-password)
- [x] frontend-lead commits all six files atomically with `Refs: TKT-045` after QA passes

## Verification

**Commit:** `0496f3e` — `docs(auth): add login/register/auth page mockups (TKT-045)`

```bash
# Verify all six files exist
ls -la docs/design/auth/

# Verify purple gradient used (style fingerprint)
grep -l "667eea" docs/design/auth/*.html | wc -l  # expect 6

# Verify no account-existence leaks on forgot-password
grep -i "not found\|does not exist\|invalid email" docs/design/auth/forgot-password.html  # expect no matches

# Verify OPAQUE loading state present
grep "Preparing secure login" docs/design/auth/login.html   # expect 1 match
grep "Preparing secure login" docs/design/auth/register.html # expect 1 match
grep "Preparing secure login" docs/design/auth/reset-password.html # expect 1 match

# Verify ARIA labels on form elements
grep "aria-label" docs/design/auth/login.html | wc -l   # expect ≥3
```

**All acceptance criteria checked off below.**

## Risks / open questions

- **Risk:** OPAQUE WASM client library availability for Go/WASM may not be production-ready at P0. Mitigation: loading state is correct even if the underlying lib is stubbed; the UX pattern holds.
- **Risk:** SAML/OIDC SSO UX is hard to mock without a real IdP. Mitigation: sso-login shows only the pre-redirect UX (tenant context + button); actual IdP interaction is out of scope.
- **Open question:** Should "Remember me" extend the refresh-token lifetime (and by how much), or is it a session-only hint? Deferred to auth ADR (ADR-003).
- **Open question:** Is there a "Client" role distinction from "Provider" at the auth layer, or is role just a profile attribute? Deferred to backend-lead.
