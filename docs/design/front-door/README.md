# Front Door — Product Entrypoint Mockups (TKT-096)

Public main entrypoint routing the three audiences (tenant org admin, provider,
client) into the right journey. Sibling layer to `docs/design/landing.html`
(TKT-046 copy preserved, not rewritten) and entry map over
`docs/design/onboarding/` journeys + `docs/design/auth/` login.

## File inventory

| File                     | Variant                                                | Description                                                                                                                                                         |
| ------------------------ | ------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `front-door.html`        | Desktop (responsive 900px/640px)                       | Segmented audience picker (org / provider / client), signed-out vs signed-in header states via preview switcher, per-audience console strip, journey cross-link map |
| `front-door-mobile.html` | Mobile companion (≤480px container, P3M/C3M precedent) | Stacked accordion doors (one per audience), compact signed-out header, stacked signed-in console rows                                                               |

## Entry CTA → journey target map (TKT-046 vocabulary)

| Audience                     | Entry CTA                          | Target file                                  | Journey step                         |
| ---------------------------- | ---------------------------------- | -------------------------------------------- | ------------------------------------ |
| Org admin (SMB)              | Start Free Trial                   | `../onboarding/tenant-step1-org.html`        | T1 · Configure Your Organization     |
| Org admin (Enterprise)       | Book a Demo                        | Sales → same T1 wizard                       | T1 (sales-provisioned)               |
| Provider (org / independent) | Become a Partner                   | `../onboarding/provider-type-select.html`    | P0 · branch select (TKT-050)         |
| Provider (invited)           | Accept invitation                  | `../onboarding/provider-invite.html`         | P1 · invite landing                  |
| Client (signup-first)        | Sign Up                            | `../onboarding/client-signup.html`           | C1 · registration                    |
| Client (discovery-first)     | Browse Providers                   | `../onboarding/client-discovery.html`        | C2 · discovery                       |
| Any (signed out)             | Sign in                            | `../auth/login.html`                         | TKT-045 auth                         |
| Org admin (signed in)        | Go to / Open Console               | `../onboarding/admin-console-dashboard.html` | B2 console (TKT-092, `b2.org_admin`) |
| Provider (signed in)         | Go to / Open Dashboard             | `../onboarding/provider-availability.html`   | P3 dashboard state                   |
| Client (signed in)           | Find Providers / Continue Browsing | `../onboarding/client-discovery.html`        | C2                                   |

## Header states

- **Signed out:** `Sign in` → `../auth/login.html` (TKT-045) + `Get Started` anchor to picker.
- **Signed in:** per-audience console link — org admin (`b2.org_admin`) → admin console
  dashboard; provider (`c.provider`) → provider dashboard; client → discovery.
  Demonstrated via the mockup-only "Preview as" switcher (not production UI).

## Conventions

- Palette `--color-primary-600: #667eea` / `--color-primary-700: #764ba2`
  (same variables as `landing.html` + onboarding files).
- Valid `<!doctype html>`, responsive breakpoints `@media (max-width: 900px)` /
  `(max-width: 640px)`, B2-correct role labels (`b2.org_admin`, `c.provider`).
- TKT-046 two-phase provisioning copy preserved verbatim on org cards; provider
  entry enforces TKT-050 invite-only branch (no open signup).
