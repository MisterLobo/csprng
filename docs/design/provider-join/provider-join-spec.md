# Provider Join — Journey & Wizard Spec

Design-only spec for the provider join journey and the single wizard that carries it.
Ticket: [TKT-050c](../../tickets/TKT-050c-provider-join-wizard-mockups.md) — lettered design child of
[TKT-050](../../tickets/TKT-050-provider-journey-impl.md) (provider journey family; onboarding-UX
lineage via [TKT-044](../../tickets/TKT-044-onboarding-ux.md)).
Mockups: this directory, `provider-join-*.html`. No production code; the build (if any
rework is needed) is a follow-up `frontend-nextjs` / `frontend-styling` ticket, not this one.

Canonical journey authority: [ADR-040](../../adr/ADR-040-unauthenticated-provider-intake.md)
(anonymous intake D1–D6, ordered ledger D7). Implementation authority: the TKT-331 family
(parent [TKT-331](../../tickets/TKT-331-adr040-unauthenticated-provider-intake-parent.md)).
Built surface at HEAD: `apps/web/src/app/provider/join/provider-join-wizard.tsx`
(intake → password → profile → availability), with the shared `ProfileForm`
(`apps/web/src/app/provider/profile/profile-form.tsx`) and `AvailabilityForm`
(`apps/web/src/app/provider/availability/availability-form.tsx`) it reuses.
Legacy mockups: [TKT-044](../../tickets/TKT-044-onboarding-ux.md) (`docs/design/onboarding/`,
`provider-invite.html` / `provider-profile.html` / `provider-availability.html`) — invite-first,
pre-ADR-040. This spec **supersedes their provider pages as the design reference**; it does not
delete or rewrite them (append-only history).

## Records this spec is grounded in (no new facts invented)

| Fact                                                                                                                                                                                                                       | Source                                   |
| -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------- |
| Intake is unauthenticated end-to-end; no bearer, no account, no provider row before approval                                                                                                                               | ADR-040 D1                               |
| Tenancy is gateway-forced from the Host-derived slug (`x-tenant-id`), never caller-declared; a caller-declared tenant is refused `INVALID_ARGUMENT`                                                                        | ADR-040 D2                               |
| Submission creates a **pending record** (`pending_review`), never a membership/provider row; approval/release is the sole producer of those rows                                                                           | ADR-040 D3–D4                            |
| Duplicate submission key → idempotent return of the existing pending id, byte-identical shape, no existence leak                                                                                                           | ADR-040 D6                               |
| Redemption token: single-use, hash-at-rest (SHA-256), 168h expiry, bound to one pending record; emailed link is `?token=` on `/auth/provider-invite-accept`, stripped from history, `no-referrer`, `noindex`, never logged | ADR-040 D7 Step 1 (round-13 pins)        |
| OPAQUE enroll ceremony runs under accept; anchor established by the click (mailbox possession); **no second email verification**                                                                                           | ADR-040 D7 Step 3                        |
| One login page for everyone: `/auth/login`; no provider-specific login surface                                                                                                                                             | ADR-040 D7 Step 4                        |
| Bookable gate is `providers.status == 'active'` only; profile/availability are **not** booking-path preconditions today (TKT-331n owns the obligation question)                                                            | ADR-040 D7 Step 6–7                      |
| Wizard stages, gating, token-strip, post-login resume, shared forms                                                                                                                                                        | `provider-join-wizard.tsx` (TKT-331i)    |
| Cross-identity email reuse in one tenant → distinct `409 email_taken` ("email is already taken"); same-bytes repeat stays idempotent; same email in another tenant is an ordinary success                                  | TKT-331 parent decision log (2026-11-09) |

## Actors and perimeter

|                  | Anonymous applicant               | Returning applicant (email link)                                     | Authenticated provider                             |
| ---------------- | --------------------------------- | -------------------------------------------------------------------- | -------------------------------------------------- |
| Auth             | none (no bearer)                  | redemption token (`?token=`), then OPAQUE ceremony inline            | cached Core JWT (in-memory token store)            |
| Tenant source    | Host slug → gateway `x-tenant-id` | token row's tenant binding (never caller-supplied email)             | JWT claims                                         |
| What they can do | submit evidence → pending record  | claim the pending record into an anchor, finish profile/availability | edit profile/availability on the standalone routes |

## Journey map (entry points, branches, exits, resume)

Entry points (all land on the **same** `/provider/join` wizard — there is no second join surface):

1. **Self-join (no invite):** marketplace front door / landing CTA → `/provider/join` → intake stage.
2. **Emailed approval link:** `/auth/provider-invite-accept?token=…` → page is a **pure caller**: it
   pushes `/provider/join?token=…` and never calls accept itself; the wizard captures the token,
   strips it from the address bar (`history.replaceState`), and advances to the password stage.
3. **Post-login return:** a cached JWT exists (e.g. unified login completed) → wizard resumes at
   the profile stage. Direct visits to `/provider/profile` or `/provider/availability` without a
   cached token **redirect into the wizard** — they never 401 in place.
4. **Direct deep link to `/provider/join`** with no token and no JWT → intake stage.

```text
                    ┌──────────────────── entry points ────────────────────┐
     front door     │  /provider/join (no token)      emailed ?token= link  │
  ─────────────────►│  /provider/join (cached JWT)    /provider/profile ────┼─► redirect (no JWT)
                    └───────────────┬──────────────────┬───────────────────┘
                                    ▼                  ▼
                              STAGE 1 intake     STAGE 2 password
                              email + evidence   OPAQUE enroll + login mint
                                    │                  │ acceptInvite(token, record)
              ┌── non-empty set ────┤                  ▼
              ▼                     │            STAGE 3 profile
     ┌─────────────────┐  empty set│            (shared ProfileForm)
     │ pending_review  │◄──────────┘                  │ onSaved
     │ TERMINAL state  │  auto-release: token in      ▼
     │ (no token)      │  same response ──► STAGE 2  STAGE 4 availability
     └─────────────────┘                               (shared AvailabilityForm)
              │                                             │
              ▼ (approval, out of wizard)                   ▼
     email link (Step 2 send) ──► entry point 2 ──► ... ──► bookable
     (providers.status='active' is the only gate; Step 6 obligation = TKT-331n)
```

Branches and exits:

- **Intake, requirements empty + attached** ("No documents are required") → submit → auto-release
  path → password stage. Copy must not ask for evidence that does not exist.
- **Intake, requirements empty + not attached** ("…asked once the provider joins a marketplace,
  not now") → submit → terminal `pending_review` acknowledgement. No token, no next stage.
- **Intake, requirements non-empty** → submit → `pending_review` terminal state
  ("Submitted. Your submission is pending review."). **Exit:** the wizard stops here by design —
  there is no token to redeem, so it must never push to a profile route it cannot authenticate
  against. Resume is by re-submitting with the same idempotency key (idempotent return) or by the
  emailed link when approval sends one.
- **Resubmission (same key)** → existing pending id, same success shape. The UI must not render
  "already exists" copy — that would leak the first submission's existence (ADR-040 D6).
- **Abandon mid-wizard:** refresh loses the in-memory JWT (token store is in-memory). On return:
  no token → intake; `?token=` present → password stage; cached JWT present → profile stage.
  Intake field values are **not** persisted across abandonment in the built wizard — that is a
  named gap, not a promise this spec makes (see Open questions Q2).
- **Decline:** on the link page only (`declineInvite`), routing to `/auth/login`. No decline UI
  inside the wizard.
- **Failure exits:** every refusal below returns the user to the current stage with an inline
  error; no stage is skipped, no partial grant is shown. The pending record never becomes a
  grant at any point in the UI.

## Wizard step-by-step (wireframe-in-words)

Shell (all stages): page title = stage name; one primary action per stage; "Back" only where a
previous stage in the same session exists (password → intake is **not** offered once a token is
claimed — the token is bound to the submission, going back would invite a second submission);
progress is a 4-item step list (1 Intake · 2 Password · 3 Profile · 4 Availability) with
`aria-current="step"` on the current item and completed items marked done, not clickable back
into a consumed token. Terminal `pending_review` replaces the step list with a status panel.

### Stage 1 — Intake (`provider-join-intake.html`)

| Field                                                                | Source                                      | Validation (client, before submit)                                                             | Error copy                                                     |
| -------------------------------------------------------------------- | ------------------------------------------- | ---------------------------------------------------------------------------------------------- | -------------------------------------------------------------- |
| Email                                                                | tenant-supplied, sealed server-side         | required, RFC format; **never** echoed back with tenant data                                   | "Enter a valid email address."                                 |
| Evidence fields (`requirements[].key/label`, `expires` → date input) | `GetIntakeRequirements` (vertical-resolved) | all required non-empty; expired-date shape checked by native date input                        | "Missing required evidence: {label}." (key list, as built)     |
| (no tenant field)                                                    | —                                           | **no tenant input exists**; a caller-supplied tenant is refused server-side `INVALID_ARGUMENT` | generic — "This submission could not be accepted." (no oracle) |

Submit → loading state ("Submitting evidence", `aria-live="polite"`, button disabled) →
branch: `missing[]` → inline `role="alert"` list, stay on stage; `redemption_token` → advance
in-page to Stage 2 (no route change); neither → terminal pending-review panel.

### Stage 2 — Password (`provider-join-password.html`)

Reached via `?token=` caller entry or via the Stage-1 auto-release token. The token itself is
**never rendered, never logged, stripped from the URL on capture** — the mockup shows no token
field at all, deliberately.

| Field                                                              | Validation                                                                                                                                | Error copy                                                          |
| ------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------- |
| Email (same address as intake)                                     | required; mismatch with the token row's bound email is refused server-side generically                                                    | "Email is required."                                                |
| Password (`autocomplete="new-password"`, never `autocomplete` off) | required; OPAQUE module must be ready (`initOpaque` resolved) or the button stays disabled with "Authentication module is still loading." | "Password is required." / "Authentication module is still loading." |

Sequence (pinned, not a design choice): enroll start → enroll finish (record produced) → OPAQUE
login seam (mints the Core JWT; enroll finish returns only a `bootstrap_credential`, **never**
treated as a JWT) → `setCachedToken` + server session → `acceptInvite(token, record)` →
advance in-page to Stage 3. Any ceremony failure **aborts before `acceptInvite`** — the token is
not consumed and the user retries on the same stage. Expired/consumed/unknown token → one generic
shape ("This link is no longer valid. Ask for a new link if you still need one." — never "expired
vs consumed vs unknown"). Same-token retry after a lost response recalls the accepted shape
(TKT-331 parent ruling); a _different_ token never recalls. Cross-identity email reuse →
`409 email_taken`: "That email is already registered on this marketplace. Use a different email or
sign in." — distinct from the generic refusal, by ruling.

### Stage 3 — Profile (`provider-join-profile.html`) — renders the shared `ProfileForm`

Fields (as built): display name, bio, avatar (file input, **local preview only** — no upload
transport exists at HEAD; the form never writes a `blob:` URL into `avatar_url`), service types
(comma-separated text), timezone (defaults to the detected local zone; saved zone wins on load).
Validation: display name required; timezone must be a known zone. Save → "Continue to
availability" affordance appears **only** after a successful save (`onSaved`) **and** a cached
token is present; with no token the stage never renders. Resume: post-login return lands here.

### Stage 4 — Availability (`provider-join-availability.html`) — renders the shared `AvailabilityForm`

Weekly blocks (day, start/end local, timezone, buffer minutes, active) + override blocks
(date range, blocking, reason), CRUD with re-read after every mutation. Validation: end after
start; timezone known; buffer ≥ 0. The bookings region is honest: "Booking hold and refund state
is not served by an endpoint yet." — never a fake count. Reaching this stage requires
profile-done **in this session** + a cached token; deep links redirect into the wizard.
Note: availability completion is a **wizard completion marker only** — it is not a booking-path
precondition (ADR-040 D7 Step 6; obligation owned by TKT-331n). Copy must not promise "you can
now receive bookings" beyond what the bookable gate actually checks.

## Cross-cutting states (`provider-join-states.html`)

| State                                | Wireframe-in-words                                                                                                                                                                                                                                          |
| ------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Pending review (terminal)            | Status panel, `role="status"`: "Submitted. Your submission is pending review." + what happens next (an emailed link arrives if approved; re-submit with the same key returns the same outcome) + "Start over" only where it cannot create a second identity |
| Intake load failure                  | `role="alert"`: "We couldn't load the requirements for this marketplace. Try again." + retry button; never a blank form                                                                                                                                     |
| Resume banner (cached JWT found)     | "You're signed in. Continuing where you left off." → profile stage; dismissible without losing the session                                                                                                                                                  |
| Abandoned intake (refresh, no token) | Intake re-renders empty; a neutral note "Your previous answers weren't saved." — honest, because values are not persisted (Q2)                                                                                                                              |
| Token invalid/expired/consumed       | Single generic message (above); **no** distinction between the three cases in copy or timing                                                                                                                                                                |
| `email_taken` (409)                  | Distinct copy (Stage 2); the invite/token row is not consumed                                                                                                                                                                                               |
| Slow network / OPAQUE not ready      | Disabled primary button + `aria-live="polite"` status text; never a spinner with no label                                                                                                                                                                   |

## Accessibility (implementer contract)

- Every input has a programmatic `<label>` (`htmlFor`/`id`, or wrapping label); evidence fields
  are grouped in `<fieldset>`/`<legend>` ("Evidence requested").
- Stage changes move focus to the stage `<h2>` (`tabIndex={-1}`); the step list uses
  `aria-current="step"`; loading uses `aria-live="polite"`; errors use `role="alert"`.
- Errors are text + icon, never color alone; focus moves to the first invalid field on submit.
- Touch targets ≥ 44px on mobile; the availability block editor is a stacked list on narrow
  viewports (see `provider-join-mobile.html`), same fields, no hover-only affordances.
- The redemption token is never in the DOM as text, never in a log, and the page carries
  `no-referrer` + `noindex` posture per ADR-040 D7 Step 1.

## Responsive

- ≥ 768px: centered column (max-width ~28rem for intake/password; profile/availability form
  width as built), step list horizontal.
- < 768px: single column, full-width primary action pinned at the bottom of the form, step list
  collapses to "Step N of 4 — {stage}" plus a compact progress bar; availability blocks stack
  per-day with a delete affordance that does not require hover.

## Scope boundary (who owns what)

| Interface consumed                                      | This ticket (TKT-050c) owns                                           | Owning ticket/lane owns                                                                |
| ------------------------------------------------------- | --------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| ADR-040 journey rulings (D1–D7)                         | how they read in UI copy, order, and states                           | ADR-040 (byte-frozen accepted record); TKT-331 family (build)                          |
| Wizard stages/gating/token handling                     | the design spec + mockups above                                       | `provider-join-wizard.tsx` as built (TKT-331i); any rework = new frontend build ticket |
| Profile/availability forms                              | their place in the wizard + stage gating                              | shared form components as built (TKT-331i/j); content changes = build ticket           |
| Pending-record lifecycle, token store, release          | only the user-visible consequences (terminal state, generic refusals) | TKT-331a/b/e/f/l/m (Core/gateway); TTL/abuse = TKT-331m                                |
| Step-6 obligation (profile/availability before booking) | states the gate honestly; decides nothing                             | TKT-331n (product decision)                                                            |
| Legacy TKT-044 provider pages                           | superseded as design reference (this spec)                            | TKT-044 file itself stays untouched (append-only history)                              |

## Open questions (for `product`, not decided here)

- **Q1 — Pending-review resume.** Is there a user-facing way to check "is my submission still
  pending?" today (idempotent re-submit only), or is that a gap to close? Owner: `product`.
- **Q2 — Intake draft persistence.** Should abandoned intake values survive a refresh (and if so,
  where — local only, given no identity exists pre-submit)? Owner: `product` + `security`
  (PII at rest on an anonymous device).
- **Q3 — Decline path from the wizard.** Decline exists only on the link page; should the wizard
  offer it, and what happens to the pending record? Owner: `product`.
- **Q4 — Evidence file uploads.** Requirements are text/date today; regulated verticals may need
  documents — no upload transport is designed here (avatar upload has the same gap, as built).
- **Q5 — Availability-done wording.** Until TKT-331n rules the Step-6 obligation, wizard copy must
  not imply availability is required for bookability. Owner: `product` (via TKT-331n).
