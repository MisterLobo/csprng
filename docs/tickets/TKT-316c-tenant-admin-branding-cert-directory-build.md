<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant-admin onboard — Slice C branding/certifications/public-directory build

- **Type:** feature
- **Priority:** P5
- **Tags:** frontend
- **Status:** open
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) frontend-dev (implementer); (pending) frontend-testing (testing); (pending) frontend-qa (QA); (pending) frontend-lead (closer)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

Production pages for branding, certifications, and public directory exist in `apps/admin` on the tenant origin: logo upload is client-side preview only (no backend exists), certifications display is verify-marked with unverified claims hidden from public surfaces, and directory opt-in defaults off — nothing on these pages persists or transmits to an invented backend.

## Background / context

- Parent: [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) (family governor; this ticket is build Slice C, a child of TKT-316). Mockup slice source: [TKT-313](TKT-313-tenant-admin-branding-stubs-mockups.md) (branding/certifications/public-directory portion) and the spec's Branding + stubs extension in [tenant-admin-onboard-spec.md](../design/tenant-admin-onboard/tenant-admin-onboard-spec.md).
- Verified at cut time: the frozen tenant-journey client (`apps/admin/src/lib/tenant-journey/api.ts`) has no branding, logo-upload, certification, or directory endpoint — `TenantDetail` carries no branding/certification/directory fields. Mockups confirm: logo = mock file input, certifications = verified vs unverified states with unverified hidden publicly, directory = explicit opt-in default off, pre-consent public data blind-indexed only.
- Perimeter: same as Slices A/B — `b2.org_admin`, tenant session, tenant origin, under the `/tenant-onboard` gate (TKT-316a owns the gate). Pro-tier gating for custom branding exists in the billing mockup (plan select); this slice displays branding regardless of plan and does not enforce tier logic.

## Scope

- In scope:
  - Three routes under `apps/admin/src/app/tenant-onboard/`: `branding`, `certifications`, `public-directory` (each `page.tsx`, client components, `wizard-ui` classes).
  - Logo file input with client-side preview (PNG/SVG, 256×256 primary / 64×64 small display sizes), brand color pickers (platform palette fallback), certification list with verify/unverified states, directory opt-in toggle (default off) with private/public visibility explanation.
- Out of scope / non-goals:
  - Real upload: no upload endpoint exists; no fetch, no multipart, no object storage call in this slice.
  - Certification verification mechanism, claimable set, expiry/renewal (VERIFY per spec; future compliance ticket).
  - Directory persistence, public listing rendering, blind-index behaviour, and any PII exposure (no public surface is built here).
  - Consent receipts and dashboard (Slice D, TKT-316d); integrations (Slice B); core pages (Slice A).

### Per-interface boundary table

| Interface | This slice's half | Owner of the other half |
| --------- | ----------------- | ----------------------- |
| Tenant session gate (`/tenant-onboard`) | Pages render beneath the gate; no gate logic owned here | TKT-316a (Slice A) |
| Frozen tenant-journey client | Not used: no branding/cert/directory field exists in `TenantDetail`; no read/write attempted | TKT-277d contract (frozen) |
| Logo upload backend | Not built: file input + `URL.createObjectURL` preview only, value never sent; preview revoked on unmount | Future upload endpoint ticket (object storage) — named in Risks |
| Certification verification | Display only: verified rows show a verified marker; unverified rows show unverified and a "hidden from public surfaces" note | Future compliance/verification ticket (mechanism VERIFY) |
| Directory opt-in storage | Toggle in component state, default off; every change shows a stub notice; nothing persisted | Future directory backend ticket |
| Public directory surface | Not built (no public rendering of tenant data in this slice) | Future public-surface ticket; pre-consent blind-index rule owned there |
| Brand colors | Color inputs in component state with platform palette shown as fallback; stub notice on save, no persistence | Same future branding-persistence ticket as logo upload |

## Implementation details

- Routes: `apps/admin/src/app/tenant-onboard/branding/page.tsx`, `.../certifications/page.tsx`, `.../public-directory/page.tsx`. Client components; `fetch(` count in added files = 0.
- Branding: `<input type="file" accept="image/png,image/svg+xml">`; on select, validate extension client-side (non-PNG/SVG → inline error, no preview); preview via `URL.createObjectURL` in a 256×256 box and a 64×64 box; `URL.revokeObjectURL` on unmount/replace; platform placeholder (inline SVG data URI or CSS box) shown before any selection and as fallback. Primary/secondary color inputs with the platform palette swatches as fallback; save button shows the stub notice naming this ticket.
- Certifications: static list (SOC2, HIPAA rows from the mockup) each with a state field in component state defaulting to unverified except one verified example row; verified rows render a "Verified" marker; unverified rows render "Unverified — hidden from public surfaces"; no claim-submission form, no verification action.
- Public directory: opt-in toggle (`role="switch"`, initial `checked={false}`), private/public visibility explainer text (blind-indexed aggregates only, no PII until mutual consent/confirmed booking), toggle change shows the stub notice naming this ticket; default state is verifiably off on first render.
- Stub notice text (all three pages): "Not persisted — backend for this page does not exist yet (TKT-316c)."

## Plan

1. Build the three pages per the field tables above; no fetch, no storage writes, logo preview client-side only.
2. Add Jest specs under `apps/admin/src/app/tenant-onboard/` covering: file accept filter, non-image rejection, preview creation/revocation, verified/unverified rendering, opt-in default off, stub notices, zero fetch.
3. QA gate (owner: testing + QA agents + team lead): run the scoped suite with coverage (`cd apps/admin && npx jest --runInBand --coverage`), static analysis (`npx tsc --noEmit` from `apps/admin`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | Logo preview via `URL.createObjectURL`, never uploaded | No upload endpoint exists in the frozen client and object storage is a backend ticket's surface; a preview proves the interaction and display sizes without inventing an upload contract or storing an image anywhere. | Posting to a guessed upload route (rejected: contract invention; also sends tenant IP to an endpoint nobody owns). |
| 2026-11-05 | Certifications display-only; unverified rows state they are hidden publicly | The spec marks the verification mechanism VERIFY and the mockup rule is unverified claims stay off public surfaces; a claim form without verification would let tenants publish unverified compliance claims. | Claim-submission form (rejected: implies a verification pipeline that does not exist). |
| 2026-11-05 | Directory opt-in is component state, default off, stub-noticed | The spec requires explicit opt-in default off and pre-consent blind-indexing; persisting the toggle would need a directory backend that does not exist, and defaulting on would violate the spec's core rule. | Persisting via `patchTenant` (rejected: `PatchTenantRequest` has no directory field; widening it is a contract change owned by TKT-277d). |
| 2026-11-05 | No tier enforcement for branding on this slice | Plan gating is billing-engine behaviour; the mockup shows branding as a Pro feature but this slice has no plan source (no refetch per boundary table) and inventing a gate would duplicate Slice A's billing page. | Reading plan via `getTenant` here (rejected: duplicates Slice A surface and still would not enforce anything server-side). |

## Acceptance criteria

- [ ] AC1 — Routes exist: `test -f apps/admin/src/app/tenant-onboard/branding/page.tsx && test -f apps/admin/src/app/tenant-onboard/certifications/page.tsx && test -f apps/admin/src/app/tenant-onboard/public-directory/page.tsx && echo routes-ok` prints `routes-ok`.
- [ ] AC2 — Zero network calls / zero storage writes: `grep -rn "fetch(" apps/admin/src/app/tenant-onboard/branding/page.tsx apps/admin/src/app/tenant-onboard/certifications/page.tsx apps/admin/src/app/tenant-onboard/public-directory/page.tsx | wc -l` prints `0` and `grep -rni "localStorage\|sessionStorage\|document.cookie" apps/admin/src/app/tenant-onboard/branding apps/admin/src/app/tenant-onboard/certifications apps/admin/src/app/tenant-onboard/public-directory | wc -l` prints `0`.
- [ ] AC3 — Logo accept filter + preview lifecycle: `grep -c 'accept="image/png,image/svg+xml"' apps/admin/src/app/tenant-onboard/branding/page.tsx` prints `1`, `grep -c "createObjectURL" apps/admin/src/app/tenant-onboard/branding/page.tsx` prints `>= 1`, `grep -c "revokeObjectURL" apps/admin/src/app/tenant-onboard/branding/page.tsx` prints `>= 1`.
- [ ] AC4 — Certifications verify-marked: `grep -c "Verified" apps/admin/src/app/tenant-onboard/certifications/page.tsx` prints `>= 1`, `grep -c "Unverified" apps/admin/src/app/tenant-onboard/certifications/page.tsx` prints `>= 1`, `grep -c "hidden from public" apps/admin/src/app/tenant-onboard/certifications/page.tsx` prints `>= 1`.
- [ ] AC5 — Directory opt-in default off: `grep -c "checked={false}" apps/admin/src/app/tenant-onboard/public-directory/page.tsx` prints `>= 1` and `grep -c 'role="switch"' apps/admin/src/app/tenant-onboard/public-directory/page.tsx` prints `>= 1`.
- [ ] AC6 — Stub notices on all three pages: `grep -rln "Not persisted" apps/admin/src/app/tenant-onboard/branding apps/admin/src/app/tenant-onboard/certifications apps/admin/src/app/tenant-onboard/public-directory | wc -l` prints `3`.
- [ ] AC7 — Scoped tests green: `(cd apps/admin && npx jest --runInBand src/app/tenant-onboard/branding src/app/tenant-onboard/certifications src/app/tenant-onboard/public-directory)` exits `0`.
- [ ] AC8 — Typecheck green: `(cd apps/admin && npx tsc --noEmit)` exits `0`.
- [ ] AC9 — Doc-integrity gate green: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION 0`.

## Verification

```bash
test -f apps/admin/src/app/tenant-onboard/branding/page.tsx && echo routes-ok  → routes-ok
grep -rn "fetch(" apps/admin/src/app/tenant-onboard/branding/page.tsx apps/admin/src/app/tenant-onboard/certifications/page.tsx apps/admin/src/app/tenant-onboard/public-directory/page.tsx | wc -l  → 0
grep -c 'accept="image/png,image/svg+xml"' apps/admin/src/app/tenant-onboard/branding/page.tsx  → 1
grep -c "checked={false}" apps/admin/src/app/tenant-onboard/public-directory/page.tsx  → >= 1
(cd apps/admin && npx jest --runInBand src/app/tenant-onboard/branding src/app/tenant-onboard/certifications src/app/tenant-onboard/public-directory)  → exit 0
(cd apps/admin && npx tsc --noEmit)  → exit 0
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION 0
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- Logo upload and branding persistence need a future backend ticket (endpoint + object storage + `TenantDetail` fields or a branding resource); until then branding changes are session-only by design, and the stub notice says so.
- Certification verification is VERIFY in the spec; if compliance later defines the claimable set, the static list here is replaced by that ticket, not extended ad hoc.
- No public surface reads the opt-in state in this slice, so a tenant toggling it off has no external effect yet — the explainer text must not promise otherwise.

## Files touched (TKT-316c)

- `docs/tickets/TKT-316c-tenant-admin-branding-cert-directory-build.md` — this ticket (created, docs-only cut; no `apps/` paths in this commit).
