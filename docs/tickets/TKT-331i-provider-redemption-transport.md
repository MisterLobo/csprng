<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331i — Provider redemption transport (OPAQUE layering + gateway redemption route)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, frontend
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

The unbuilt Part 3 redemption transport lands: the web page `/auth/provider-invite-accept` drives the existing OPAQUE ceremony (`authEnrollStart`/`authEnrollFinish`) underneath `providerApi.acceptInvite` instead of posting an empty body, and a gateway redemption route consumes `provider_redemption_tokens` through the landed `RedeemProviderSubmission` seam (single-use, generic error) — completing ADR-040 D7 Step 1's server-side layering on top of TKT-331f's done Core seam and page posture.

## Background / context

ADR-040 D7 Step 1 pins the layering once: "`providerApi.acceptInvite` drives the existing OPAQUE `authEnrollStart`/`authEnrollFinish` underneath, and the redemption consumes the pending record into the anchor that ceremony establishes (step 3)". Step 3 pins the ceremony: the existing OPAQUE ceremony (`startOpaqueRegistration`/`finishOpaqueRegistration`) driven through `authApi.authEnrollStart`/`authApi.authEnrollFinish` (`apps/web/src/lib/auth/api.ts:442,453`), the same ceremony `/auth/register` drives (`apps/web/src/app/auth/register/page.tsx:53,67`).

Verified at cut: TKT-331f is `done` — Core `RedeemProviderSubmission(ctx, tokenHash)` (`apps/core/internal/authz/redemption.go:90`, single-use via `consumed_at`, generic `ErrInvitationNotFound` shape for unknown/used/expired, `ProviderRedemptionStore` seam nil-fails-closed) and the link-page URL posture (layout meta referrer/robots; `history.replaceState` strip at `page.tsx:58`) are landed. What is NOT present: `page.tsx` `onAccept` calls `providerApi.acceptInvite(token)` (`page.tsx:54`) with no OPAQUE step, and `acceptInvite` POSTs `body: {}` (`apps/web/src/lib/provider-journey/api.ts:197-207`) — the ceremony never runs and no gateway route consumes the token table. The token store `tenant_template.provider_redemption_tokens` (TKT-331e, `done`) carries `submission_key`/`email_lookup`/`token_hash`/`expires_at`/`consumed_at` per the D7 Step 1 pin. Parent: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md).

## Scope

- In scope:
  - Web page layering: `page.tsx` `onAccept` runs `startOpaqueRegistration(password)` → `authApi.authEnrollStart(sub, registrationRequest)` → `finishOpaqueRegistration(...)` → `authApi.authEnrollFinish(sub, registrationRecord)`, mirroring the `/auth/register` sequence, then calls `providerApi.acceptInvite(token, record)` with the OPAQUE record. Which half is this ticket's work: the page-side ceremony order + passing the record.
  - `api.ts` `acceptInvite` shape change: the POST body carries the OPAQUE `record` (replacing `body: {}`); this ticket owns the body shape and nothing else in that function.
  - Gateway redemption route: a thin forwarder POST route that hashes the presented bare token (SHA-256 hex, the `token_hash` comparison value) and calls the Core redemption seam; on seam failure it returns the generic shape (no used/expired/unknown distinction). The route consumes only `RedeemProviderSubmission` — it never reads the token table directly.
  - Proxy forwarding for the redemption route path only (the proxy's deferred-path list shrinks by exactly this path).
- Out of scope / non-goals:
  - The Core redemption seam itself (`RedeemProviderSubmission`, token store, approval-send) — landed by TKT-331e/TKT-331f; this ticket consumes it unchanged.
  - The `/auth/register` consumer page and its ceremony — unchanged; this ticket mirrors its call order, never edits it.
  - Invitation issue/list/decline and provider-profile transport — TKT-331j owns those; this ticket never removes a `NOT_YET_SERVED` marker that TKT-331j owns.
  - New page, new URL, token-in-fragment — the page, `?token=` read, and URL posture are landed (TKT-331f) and untouched.

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| `RedeemProviderSubmission` (`apps/core/internal/authz/redemption.go:90`) | Gateway route caller: hash presentation, generic-shape mapping | TKT-331f owns the seam + store contract; this ticket never changes its signature or semantics |
| `authEnrollStart`/`authEnrollFinish` (`apps/web/src/lib/auth/api.ts:442,453`) | Page call order under `onAccept` | Auth lane owns the OPAQUE ceremony + anchor; this ticket never redefines the ceremony |
| `acceptInvite` in `api.ts` | POST body shape (OPAQUE record) | TKT-331j owns removing its `NOT_YET_SERVED` marker; body-shape and marker-removal land independently, neither blocks the other's close |
| Proxy deferred-path list | The redemption route path only | TKT-331j owns the invitations/profile path removals |

## Implementation details

- **Page ceremony order (committed):** `onAccept` → `startOpaqueRegistration` → `authEnrollStart` → `finishOpaqueRegistration` → `authEnrollFinish` → `acceptInvite(token, record)` → existing `history.replaceState` strip + `router.push('/provider/profile')`. The `sub` value is the ceremony's bound email, matching the token row's `email_lookup` copy per the D7 Step 1 pin; a ceremony failure aborts before `acceptInvite` is called (no redemption attempt without a finished ceremony).
- **`acceptInvite` body (committed):** `POST /invitations/<token>/accept` with JSON body `{ record: string }` (the OPAQUE registration record from `finishOpaqueRegistration`). The bare `token` stays in the path only; it is never placed in the body, a header, or a log event (ADR-040 URL posture).
- **Gateway redemption route (committed):** `POST` route on the gateway provider-journey surface, path pinned at landing to the client's `/invitations/:token/accept` call so no client rename is needed; handler computes `sha256hex(bare token)` and invokes the Core seam `RedeemProviderSubmission(ctx, tokenHash)`; seam error → generic `ErrInvitationNotFound`-equivalent response shape (byte-identical for unknown/used/expired); seam success → `{ accepted: true }`. No direct token-table access from the gateway.
- **Proxy (committed):** the redemption route path is removed from the proxy's `isDeferredPath` set (`apps/web/src/app/api/provider-journey/[...path]/route.ts`) and forwarded like the other served paths; every other deferred path stays deferred until TKT-331j lands.
- **Boundary restated:** this ticket adds transport only — page call order, one request-body shape, one thin gateway forwarder, one proxy path removal. It adds no Core semantics, no new table, no new ceremony.

## Plan

1. Page OPAQUE layering under `onAccept` + `acceptInvite` body shape; jest coverage for the call order (ceremony failure → no `acceptInvite` call).
2. Gateway redemption route consuming `RedeemProviderSubmission` + proxy path removal; gateway jest spec (success → `{ accepted: true }`; seam refusal → generic shape; token never logged).
3. QA gate (owner: testing + QA agents + team lead): scoped per runtime — Go: `go test ./apps/core/internal/authz/ -run 'TestRedeemProviderSubmission' -coverprofile=coverage.out` + `go tool cover -func=coverage.out` + `go vet ./apps/core/internal/authz/`; TS: `npx tsc --noEmit` (apps/web + apps/gateway) + `npx jest src/app/auth/provider-invite-accept src/lib/provider-journey` (apps/web) + `npx jest src/provider-journey` (apps/gateway) + `npx eslint apps/web/src/app/auth/provider-invite-accept/ apps/web/src/lib/provider-journey/`; then **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Cut as TKT-331i, lettered child of parent TKT-331 (next free letter after 331h) | `ls docs/tickets` at cut shows 331h as the highest lettered child; lettered children share numeric 331 by design (uniqueness gate excludes them) and this slice is the next unbuilt hop in the 331 family (Part 3 redemption transport) | Top-level TKT-NNN — rejected: loses family sequencing and the parent's composed close bar. Merging into TKT-331j — rejected: one ticket = one lane, one close bar; OPAQUE layering + gateway redemption is a distinct lane from wave-2 invitations/profile transport |
| 2026-11-09 | Ceremony order mirrors `/auth/register` exactly (start → enrollStart → finish → enrollFinish → acceptInvite) | ADR-040 Step 3 pins "the same ceremony `/auth/register` drives", reached via step 1's `acceptInvite` layering; mirroring the landed call order (`register/page.tsx:53,67`) is the only reading that adds no new ceremony semantics | Inventing a redemption-specific ceremony — rejected: Step 3 forbids it. Calling `acceptInvite` before `authEnrollFinish` — rejected: the anchor must exist before redemption consumes into it |
| 2026-11-09 | Priority P3, Type feature, Tags backend/frontend, Status draft | README bands: P3 = enabling work on an accepted decision, nothing currently broken; matches the whole TKT-331 family (parent + 331a–331h all P3). Draft because this cut is unreviewed — promotion runs the pre-flight loop, never this commit | P1 — rejected: no live-path defect. Open — rejected: draft blocks dispatch until the promotion loop accepts |
| 2026-11-09 | Wizard amendment (user ruling): single provider-journey wizard at `/provider/join` (intake → token → password → profile) replacing the separate link-page route + profile redirect; journey state consumed from the EXISTING global state, no new state container | Searched `apps/web/src` for a journey/global store (`zustand`, `create(`, `createStore`, `ProviderJourney`) — none exists; the only global state is the module-level in-memory token store (`apps/web/src/lib/token-store.ts`, `getCachedToken`/`setCachedToken`) plus `crk-store`. The wizard therefore holds step state in the single page's component state and consumes the minted JWT from the existing global token store — building a new store would violate the ruling. The profile form was extracted into `profile/profile-form.tsx` so the wizard's final stage and `/provider/profile` render the same form; `/provider/profile` keeps its route and redirects unauthed visits into the wizard; `/auth/provider-invite-accept` keeps its route and now pushes `/provider/join` after accept. Original AC1–AC4 are superseded by this amendment (ceremony lives in the wizard, not the accept page) | New journey store — rejected: user ruling forbids a new state container. Keeping the link page as the redemption surface — rejected: the ruling replaces the separate route with the single flow. Inlining the login ceremony in the wizard — rejected: ADR-040 D7 Step 4 pins unified login to the standard `/auth/login` page |
| 2026-11-09 | Ceremony does NOT mint the JWT — verified, not assumed | Checked `EnrollFinishResponse` (`apps/web/src/lib/auth/api.ts:173`): it carries `bootstrap_credential`, no token field. Only `authLoginFinish` returns a Core JWT, which the login page sets via `setCachedToken(tokenResult.token)` (`login/page.tsx:141`). So after the wizard's enroll ceremony + `acceptInvite`, the wizard pushes `/auth/login?redirect=/provider/join`; the login page mints + caches the JWT, and the wizard resumes at the profile stage on return (gated on `getCachedToken()` non-null). The register-page bootstrap-credential/export-key staging block was NOT copied — deferred with the post-join ceremony (register page stages for a later call-site; the wizard's password step ends at unified login) | Assuming enroll sets the cached token — rejected: it would gate the profile stage on a token that never exists. A dedicated register page — rejected: ADR-040 D7 (password inline, unified login) |
| 2026-11-09 | Availability folded into the wizard as the final stage (intake → token → password → profile → availability); ADR-040 step ordering amended to submit → profile → availability inside the wizard | ADR-040 D7 Step 6 already orders the profile checklist profile-details (a) before availability/booking-config (c), and the wizard ruling (journey stops in the wizard) requires every journey stop to be a wizard stage rather than a separate route — so the submit→availability ordering is implemented as wizard stages, not as a post-wizard route hop. The availability form was extracted to `availability/availability-form.tsx` (profile-form pattern, behaviour unchanged) so the wizard's final stage and `/provider/availability` render the same form; the route stays a caller that redirects unauthenticated visits into the wizard (mirrors the profile route). Step gating: availability is enabled only when the profile stage is done (successful save, via `ProfileForm`'s new `onSaved`) AND a cached JWT is present (`getCachedToken()`); without either, the availability form never mounts. No ADR-040 body text changes: Step 6's (a)→(c) order is preserved, now realised inside the wizard | Keeping availability as a separate post-wizard route — rejected: violates the journey-stops-in-the-wizard rule that folded profile in. Duplicating the availability form in the wizard — rejected: two copies of one form drift; the profile-form extraction is the landed pattern. Auto-advancing on profile save — rejected: the continue affordance keeps the Saved confirmation visible and makes the gating explicit |

## Acceptance criteria

- [ ] AC1 — Page drives the OPAQUE ceremony: `grep -n 'authEnrollStart\|authEnrollFinish' apps/web/src/app/auth/provider-invite-accept/page.tsx` → exit 0 with ≥2 matches.
- [ ] AC2 — Page ceremony precedes redemption: `npx jest src/app/auth/provider-invite-accept/page.spec.tsx -t 'enrolls before acceptInvite'` (run from `apps/web`) → exit 0 with exactly 1 PASS line; the test asserts `authEnrollFinish` resolves before `acceptInvite` is called.
- [ ] AC3 — Ceremony failure aborts redemption: `npx jest src/app/auth/provider-invite-accept/page.spec.tsx -t 'does not call acceptInvite when enroll fails'` (run from `apps/web`) → exit 0 with exactly 1 PASS line; the test asserts `acceptInvite` is never called when `authEnrollStart` rejects.
- [ ] AC4 — `acceptInvite` carries the record, not an empty body: `grep -n 'record' apps/web/src/lib/provider-journey/api.ts` → exit 0 with ≥1 match, and `grep -n 'body: {}' apps/web/src/lib/provider-journey/api.ts` → exit 1 (no match).
- [ ] AC5 — Gateway route consumes the seam: `grep -rn 'RedeemProviderSubmission' apps/gateway/src/` → exit 0 with ≥1 match (the gateway calls the Core seam; no direct token-table access exists in the gateway).
- [ ] AC6 — Gateway single-use + generic shape pass-through: `npx jest src/provider-journey/provider-redemption.controller.spec.ts` (run from `apps/gateway`) → exit 0 with all tests PASS; specs assert seam refusal maps to the generic shape with no used/expired/unknown distinction.
- [ ] AC7 — Redemption seam still green: `go test ./apps/core/internal/authz/ -run 'TestRedeemProviderSubmission' -count=1 -v` (run from `apps/core`) → exit 0 with exactly 3 PASS lines (single-use, generic shape, log strip).
- [ ] AC8 — Proxy forwards the redemption path: `npx jest 'src/app/api/provider-journey/[...path]/route.spec.ts' -t 'forwards the redemption route'` (run from `apps/web`) → exit 0 with exactly 1 PASS line; the test asserts the redemption path is forwarded upstream, not answered 404.
- [ ] AC9 — Static gates: `go vet ./apps/core/internal/authz/` run from the repo root → exit 0; `npx tsc --noEmit` (apps/web) → exit 0; `npx tsc --noEmit` (apps/gateway) → exit 0.

## Acceptance criteria — wizard amendment (2026-11-09, supersedes AC1–AC4 above)

- [x] AC10 — Wizard step gating: `npx jest src/app/provider/join/page.wizard.spec.tsx -t 'intake only'` (run from `apps/web`) → exit 0 with exactly 1 PASS line; no token renders intake only (no password/profile step).
- [x] AC11 — Token advances to the password step: `npx jest src/app/provider/join/page.wizard.spec.tsx -t 'password step rendered'` (run from `apps/web`) → exit 0 with exactly 1 PASS line; a `redemption_token` in the submit response advances in-page to the password step with the intake email intact.
- [x] AC12 — Ceremony precedes redemption: `npx jest src/app/provider/join/page.wizard.spec.tsx -t 'enrolls before acceptInvite'` (run from `apps/web`) → exit 0 with exactly 1 PASS line; `authEnrollFinish` resolves before `acceptInvite` is called.
- [x] AC13 — Ceremony failure aborts redemption: `npx jest src/app/provider/join/page.wizard.spec.tsx -t 'does not call acceptInvite when enroll fails'` (run from `apps/web`) → exit 0 with exactly 1 PASS line; `acceptInvite` is never called when `authEnrollStart` rejects.
- [x] AC14 — Ceremony success → profile enabled via the global token store: `npx jest src/app/provider/join/page.wizard.spec.tsx -t 'profile enabled'` (run from `apps/web`) → exit 0 with exactly 1 PASS line; with the cached JWT set (post-login return) the wizard renders the profile stage and saves through the API client; with no cached token the profile stage never renders.
- [x] AC15 — Touched suites + static gates: `npx jest src/app/provider/join src/app/provider/profile src/app/auth/provider-invite-accept` (run from `apps/web`) → exit 0, 5 suites / 31 tests PASS; `npx tsc --noEmit` (apps/web) → exit 0; `npx eslint src/app/provider/join/ src/app/provider/profile/ src/app/auth/provider-invite-accept/` → 0 errors (only pre-existing `any` warnings in specs).

## Verification

```
AC1  grep authEnrollStart|authEnrollFinish page.tsx  → exit 0, ≥2 matches
AC2  jest page.spec.tsx -t 'enrolls before acceptInvite'  → exit 0, exactly 1 PASS line
AC3  jest page.spec.tsx -t 'does not call acceptInvite when enroll fails'  → exit 0, exactly 1 PASS line
AC4  grep 'record' api.ts ≥1 match; grep 'body: {}' api.ts → exit 1, no match
AC5  grep -rn 'RedeemProviderSubmission' apps/gateway/src/  → exit 0, ≥1 match
AC6  jest provider-redemption.controller.spec.ts (apps/gateway)  → exit 0, all PASS
AC7  go test ./internal/authz/ -run 'TestRedeemProviderSubmission' (apps/core)  → exit 0, exactly 3 PASS lines
AC8  jest route.spec.ts -t 'forwards the redemption route' (apps/web)  → exit 0, exactly 1 PASS line
AC9  go vet ./apps/core/internal/authz/ → exit 0; npx tsc --noEmit (apps/web, apps/gateway) → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331i-provider-redemption-transport.md` + parent map row + index row | draft; doc-integrity gate run before commit (see session log); commit SHA recorded at close |

## Risks / open questions

- **Ceremony `sub` vs token `email_lookup` mismatch.** Step 1 binds redemption to the ceremony's bound email; if the page's `sub` diverges from the token row's copy, redemption fails generic — indistinguishable from an expired token by design (no oracle). The page must pass the same email the ceremony bound.
- **Double-submit.** A double click on accept races the single-use `consumed_at`; the second call gets the generic shape. The page's existing `submitting` flag is the mitigation; no new mechanism is pinned here.
- **Overlap with TKT-331j on `acceptInvite`.** This ticket owns the body shape; TKT-331j owns the marker removal on the same function. Neither close blocks the other (template rule 3); whichever lands second rebases its hunk.

## Files touched (TKT-331i)

| File | Change | Commit |
| --- | ------ | ------ |
| `docs/tickets/TKT-331i-provider-redemption-transport.md` | New draft ticket (this file) | pending (draft cut commit) |
| `docs/tickets/README.md` | Index row mirrored (draft, P3) | pending (draft cut commit) |
| `docs/tickets/TKT-331-adr040-unauthenticated-provider-intake-parent.md` | Subticket map gains the 331i row | pending (draft cut commit) |
| `docs/sessions/2026-11-09.md` | Cut section appended | pending (draft cut commit) |
| `apps/web/src/app/auth/provider-invite-accept/page.tsx` | OPAQUE ceremony layering under `onAccept` (planned) | pending |
| `apps/web/src/app/auth/provider-invite-accept/page.spec.tsx` | Call-order + abort jest coverage (planned — AC2/AC3) | pending |
| `apps/web/src/lib/provider-journey/api.ts` | `acceptInvite(token, record)` body shape (planned — AC4) | pending |
| `apps/gateway/src/provider-journey/provider-redemption.controller.ts` | Thin redemption route → Core seam (planned) | pending |
| `apps/gateway/src/provider-journey/provider-redemption.controller.spec.ts` | Gateway jest spec (planned — AC6) | pending |
| `apps/web/src/app/api/provider-journey/[...path]/route.ts` | Proxy forwards the redemption path (planned — AC8) | pending |
| `apps/web/src/app/api/provider-journey/[...path]/route.spec.ts` | Proxy forward assertion (planned — AC8) | pending |
| `apps/web/src/app/provider/join/provider-join-wizard.tsx` | Single-flow wizard: intake → token → password (OPAQUE enroll under accept) → profile; JWT consumed from the existing global token store (wizard amendment, landed) | pending (wizard commit) |
| `apps/web/src/app/provider/join/page.tsx` | Renders the wizard in Suspense (landed) | pending (wizard commit) |
| `apps/web/src/app/provider/join/page.wizard.spec.tsx` | Step gating + ceremony order + abort + profile-enable coverage (AC10–AC14, landed) | pending (wizard commit) |
| `apps/web/src/app/provider/join/page.spec.tsx`, `page.intake.spec.tsx` | Routing assertions updated to in-page stages (pending-review terminal state, token → password stage) | pending (wizard commit) |
| `apps/web/src/app/provider/profile/profile-form.tsx` | Profile form extracted so the wizard final stage and `/provider/profile` share it (landed, behaviour unchanged) | pending (wizard commit) |
| `apps/web/src/app/provider/profile/page.tsx` | Unauthed visits redirect into the wizard; renders the shared form | pending (wizard commit) |
| `apps/web/src/app/auth/provider-invite-accept/page.tsx` | Post-accept push now targets `/provider/join` (caller into the wizard) | pending (wizard commit) |
| `apps/web/src/app/provider/availability/availability-form.tsx` | Availability form extracted (profile-form pattern, behaviour unchanged; deprecated `React.FormEvent` → `SyntheticEvent<HTMLFormElement>` in the moved handlers) so the wizard final stage and `/provider/availability` share it | pending (availability-stage commit) |
| `apps/web/src/app/provider/availability/page.tsx` | Route stays a caller: unauthenticated visits redirect into the wizard, authed visits render the shared form (mirrors the profile route) | pending (availability-stage commit) |
| `apps/web/src/app/provider/availability/page.spec.tsx` | Router mock for the caller page | pending (availability-stage commit) |
| `apps/web/src/app/provider/profile/profile-form.tsx` | Optional `onSaved` callback fired after a successful save (wizard profile-done signal) | pending (availability-stage commit) |
| `apps/web/src/app/provider/join/provider-join-wizard.tsx` | Availability stage after profile, gated on profile-done + cached token; continue affordance | pending (availability-stage commit) |
| `apps/web/src/app/provider/join/page.wizard.spec.tsx` | Availability gating + shared-form render coverage; intake-only assertion extended | pending (availability-stage commit) |
