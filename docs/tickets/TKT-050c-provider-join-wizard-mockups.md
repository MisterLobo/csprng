<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Provider join journey & wizard — design mockups (TKT-050 family, design child)

- **Type:** docs
- **Priority:** P3
- **Tags:** design, frontend, ux
- **Status:** in-progress
- **Responsible agent:** ui-ux-design
- **Agents (lifecycle):** ui-ux-design (author/cutter, implementer, pending); frontend-nextjs (implementer, pending — build follow-up if any); frontend-styling (implementer, pending — build follow-up if any); testing (testing, pending); QA (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

Produce the design mockups + spec for the post-ADR-040 provider join journey and the single
wizard that carries it (`/provider/join`: intake → password → profile → availability), so
`frontend-nextjs` / `frontend-styling` can build or rework against a recorded design instead of
inventing stage order, gating, copy, and error states. Design-only: no frontend code, no schema,
no ADR amendment.

## Background / context

- [TKT-050](../tickets/TKT-050-provider-journey-impl.md) (parent, `done`) shipped the provider
  journey (invite accept + profile + availability) with children
  [TKT-050a](../tickets/TKT-050a-solo-provider-self-join-intake.md) (solo self-join intake, done)
  and [TKT-050b](../tickets/TKT-050b-durable-provider-profile-schema.md) (durable profile schema,
  draft). This ticket is the next lettered design child of that family.
- [TKT-044](../tickets/TKT-044-onboarding-ux.md) (`done`) produced the legacy onboarding mockups
  (`docs/design/onboarding/provider-invite.html` P1, `provider-profile.html` P2,
  `provider-availability.html` P3) — invite-first, pre-ADR-040. Those pages are superseded as
  the design reference by this ticket; the files themselves are left untouched (append-only history).
- [ADR-040](../adr/ADR-040-unauthenticated-provider-intake.md) (`accepted`, 2026-11-08) re-models
  intake as anonymous end-to-end (D1), gateway-forced tenancy (D2), pending record not membership
  (D3–D4), and the ordered ledger to bookable (D7). The implementation family is
  [TKT-331](../tickets/TKT-331-adr040-unauthenticated-provider-intake-parent.md).
- Built surface at HEAD: `apps/web/src/app/provider/join/provider-join-wizard.tsx` (TKT-331i),
  reusing the shared `ProfileForm` and `AvailabilityForm`. This ticket designs **against** that
  built wizard and names its gaps; it does not rebuild it.
- Most recent design-family precedent: `docs/design/tenant-admin-onboard/` (spec `.md` + inline-CSS
  `.html` mockups, TKT-311/312). This ticket follows that pattern in a new
  `docs/design/provider-join/` directory.

## Scope

- In scope:
  - Journey map: entry points (front door, emailed `?token=` link via the link page as pure
    caller, post-login resume, direct `/provider/join`), branches
    (empty vs non-empty requirement set, attached vs not), terminal `pending_review` exit,
    abandon/resume behavior, decline path.
  - Wizard step-by-step spec: per-stage fields, validation, progress, error states, accessibility
    contract, responsive behavior — sufficient for `frontend-nextjs` / `frontend-styling` to
    implement without inventing contract decisions.
  - Visual mockups (`docs/design/provider-join/provider-join-*.html`, inline CSS only, matching
    the repo's `--color-*` pattern and `<meta name="viewport">` rule) + the spec file
    (`docs/design/provider-join/provider-join-spec.md`).
  - Decision log with reasoning, scope boundaries, and open product questions for `product`.
- Out of scope / non-goals:
  - No frontend code (`apps/web`), no backend/gateway/Core code, no schema or migrations
    (migration policy noted, not triggered — design-only), no ADR amendment.
  - No changes to the TKT-044 legacy mockups and no changes to the TKT-331 implementation.
  - The Step-6 obligation (whether profile/availability gate booking) — owned by TKT-331n; this
    ticket only keeps wizard copy honest about it.

### Scope boundary (interfaces consumed)

| Interface consumed | This ticket (TKT-050c) owns | Owning ticket/lane owns |
|---|---|---|
| ADR-040 journey rulings (D1–D7) | how they read in UI copy, order, and states | ADR-040 (byte-frozen); TKT-331 family (build) |
| Wizard stages, gating, token handling | design spec + mockups | `provider-join-wizard.tsx` as built (TKT-331i); any rework = new frontend build ticket |
| Profile/availability shared forms | their place in the wizard + stage gating | shared form components as built (TKT-331i/j) |
| Pending-record/token lifecycle, TTL, abuse | only the user-visible consequences | TKT-331a/b/e/f/l/m (Core/gateway) |
| Step-6 obligation | states the gate honestly; decides nothing | TKT-331n (`product`) |
| Legacy TKT-044 provider pages | superseded as design reference | TKT-044 file stays untouched |

## Implementation details

- Deliverables (committed, exact paths):
  - `docs/design/provider-join/provider-join-spec.md` — journey map, per-stage fields/validation/
    progress/error/a11y/responsive, cross-cutting states, scope boundary, open questions Q1–Q5.
  - `docs/design/provider-join/provider-join-overview.html` — journey map + entry points.
  - `docs/design/provider-join/provider-join-intake.html` — Stage 1 (intake).
  - `docs/design/provider-join/provider-join-password.html` — Stage 2 (password; no token field
    is rendered, by design).
  - `docs/design/provider-join/provider-join-profile.html` — Stage 3 (shared ProfileForm).
  - `docs/design/provider-join/provider-join-availability.html` — Stage 4 (shared AvailabilityForm).
  - `docs/design/provider-join/provider-join-states.html` — terminal/abandon/resume/error states.
  - `docs/design/provider-join/provider-join-mobile.html` — responsive single-column variant.
- Mockup standard (pinned): inline `<style>` only, `--color-primary-600: #667eea` /
  `--color-primary-700: #764ba2` + `--color-gray-*` variables, `<meta name="viewport">`,
  a design-only footer naming this ticket and stating no production code, and stage pills
  (Intake · Password · Profile · Availability) with `aria-current` semantics described in spec.
- Stage order and gating are pinned to the built wizard (intake → password → profile →
  availability), not re-invented: profile requires a cached JWT; availability requires
  profile-done in-session + cached JWT; the link page pushes `/provider/join?token=` and never
  calls accept itself.
- Open product questions Q1–Q5 live in the spec; none blocks this ticket's close (they are
  recorded for `product`, not decided here).

## Plan

1. Cut this ticket as a lettered child of TKT-050 (next free letter 050c, verified free by
   `ls docs/tickets/TKT-050*` showing only 050/050a/050b); append the child-map row to the
   parent's Decision log and the index row to `docs/tickets/README.md` in the same commit.
2. Write `docs/design/provider-join/provider-join-spec.md` (journey + wizard + states + a11y +
   responsive + boundaries + Q1–Q5) and the 7 mockups above.
3. Verify: existence/grep bars (AC1–AC6) + `node scripts/gate-doc-integrity.mjs --quiet` and the
   session-stamp gates; append the session section to `docs/sessions/2026-11-09.md` stamped with
   the exact local clock time at writing.
4. Commit by explicit pathspec with `Refs: TKT-050c`; never push; foreign paths untouched.
5. QA gate (owner: testing + QA agents + team lead): re-run the AC bars (AC1–AC7), grade this
   ticket's implementation-detail quality on the house scale (B− floor), and confirm the
   doc-integrity gate (FINAL gate, read-only) is green; record the verdict in `## Audit`.
6. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, all commits landed, QA green
   cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status`
   in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Family placement: cut as **TKT-050c**, a lettered design child of TKT-050, not a standalone TKT-333 | User steer: the provider journey belongs to the TKT-050 family (invite accept + profile + availability; 050a self-join intake, 050b profile schema), with onboarding-UX lineage via TKT-044. Lettered children share the parent numeric ID (uniqueness gate treats them as children by design) and keep the family revertable in one map — the exact reason TKT-050b took the same route (parent decision log 2026-11-05). 050c verified next-free by `ls docs/tickets/TKT-050*` (only 050/050a/050b exist). | Standalone TKT-333 — rejected: orphans the family, wastes numbers, contradicts the lettered-child rule and the steer. Batching into TKT-050b — rejected: 050b is a schema slice with its own close bar; a design child is a different lane. Reopening TKT-050 — rejected: the parent's own close bar is unchanged; 050c is new design work under it, not unfinished v1 scope (same reasoning as the 050b cut). |
| 2026-11-09 | Design location: new `docs/design/provider-join/` (spec `.md` + `provider-join-*.html`), not inside `docs/design/onboarding/` | The onboarding directory is TKT-044's closed family (invite-first P1–P3). The tenant-admin precedent (TKT-311/312) put a new journey in its own directory with a spec `.md` beside the mockups, which is also how the modern reader finds the current design. A separate directory lets TKT-044's files stand untouched while the new design is unambiguous. | Extending `docs/design/onboarding/` — rejected: mixes two journey models (invite-only vs anonymous-intake) in one index and invites a reader to implement against the superseded P1–P3. Docs-only markdown with no HTML — rejected: frontend-nextjs/frontend-styling need a visual artifact to implement against, and every prior design ticket shipped HTML. |
| 2026-11-09 | Stage order/gating pinned to the built wizard (intake → password → profile → availability), with the link page as pure caller | The wizard already exists and is tested (TKT-331i AC10–AC17); a design that invented a different order would create a second source of truth and force rework for no user benefit. The spec therefore names the built behavior as the design and records gaps (intake values not persisted on abandon, availability is not a booking gate) instead of promising what the code does not do. | Designing a fresh 5-step flow with a separate register page — rejected: contradicts ADR-040 Step 4 (unified login, no provider login surface). Promising draft persistence in copy — rejected: the built wizard does not persist intake values; an honest spec names the gap (Q2) rather than papering it. |
| 2026-11-09 | Priority P3 | README bands: P3 = enabling work on an accepted decision (ADR-040), nothing currently broken. Matches the TKT-331 family precedent (all P3) and the 050b precedent (P3). | P1 — rejected: no live-path defect. P5+ — rejected: this is product-facing design for a shipped surface, not enablement plumbing. |

## Acceptance criteria

- [x] AC1 — Ticket exists with structure: `ls docs/tickets/TKT-050c-provider-join-wizard-mockups.md` → exit 0 (file exists), and `grep -c 'Structure: docs/tickets/TEMPLATE.md' docs/tickets/TKT-050c-provider-join-wizard-mockups.md` → exit 0, output ≥ 1 (header comment + this AC line).
- [x] AC2 — Priority + family linkage: `grep -E '^\- \*\*Priority:\*\* P[0-9]+' docs/tickets/TKT-050c-provider-join-wizard-mockups.md` → exit 0 with one match (`P3`); `grep -c 'TKT-050c' docs/tickets/TKT-050-provider-journey-impl.md` → exit 0, output ≥ 1 (parent child-map row); `grep -c 'TKT-050c' docs/tickets/README.md` → exit 0, output `1`.
- [x] AC3 — Spec complete: `ls docs/design/provider-join/provider-join-spec.md` → exit 0; `grep -E '^(## Journey map|## Wizard step-by-step|## Cross-cutting states|## Accessibility|## Responsive|## Scope boundary|## Open questions)' docs/design/provider-join/provider-join-spec.md | wc -l` → exit 0, output `7`.
- [x] AC4 — Mockups complete: `ls docs/design/provider-join/provider-join-*.html | wc -l` → exit 0, output `7`; `grep -L 'name="viewport"' docs/design/provider-join/*.html | wc -l` → exit 0, output `0` (no file lacks the viewport meta); `grep -L -- '--color-primary-600' docs/design/provider-join/*.html | wc -l` → exit 0, output `0` (no file lacks the design-token pattern).
- [x] AC5 — Stage order pinned: `grep -o 'intake → password → profile → availability' docs/design/provider-join/provider-join-spec.md | wc -l` → exit 0, output ≥ 1; `grep -c 'pending_review' docs/design/provider-join/provider-join-spec.md` → exit 0, output ≥ 1; `grep -c 'email_taken' docs/design/provider-join/provider-join-spec.md` → exit 0, output ≥ 1.
- [x] AC6 — Design-only: no `apps/` paths in the landing commit's file list for this ticket: `git log --format='%H' -1 -- docs/design/provider-join/` returns a SHA whose `git show --stat` lists only `docs/design/provider-join/*`, `docs/tickets/TKT-050*`, `docs/tickets/README.md`, and `docs/sessions/2026-11-09.md` → exit 0.
- [x] AC7 — Doc-integrity gate (FINAL gate): `node scripts/gate-doc-integrity.mjs --quiet` (run from repo root) → exit 0, `REGRESSION=0`. Session-stamp gates: `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs` → exit 0.

## Verification

```
AC1  ls docs/tickets/TKT-050c-provider-join-wizard-mockups.md → exists; grep Structure comment → ≥1
AC2  grep Priority → P3; grep TKT-050c in parent → ≥1; grep TKT-050c in README → 1
AC3  spec sections grep → 7
AC4  ls provider-join-*.html → 7; viewport/token-pattern lacking-file counts → 0/0
AC5  stage-order + pending_review + email_taken greps → ≥1 each
AC6  git show --stat of landing commit → only the ticket's own paths
AC7  node scripts/gate-doc-integrity.mjs --quiet → exit 0 REGRESSION=0; stamp gates → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | ui-ux-design | Ticket + spec + mockups cut; AC1–AC7 bars run; session section appended | AC1–AC7 green (see Verification); commit SHAs recorded at close |

## Files touched (TKT-050c)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-050c-provider-join-wizard-mockups.md | New design-child ticket (this file) | — |
| docs/design/provider-join/provider-join-spec.md | Journey + wizard spec (wireframe-in-words, a11y, responsive, Q1–Q5) | — |
| docs/design/provider-join/provider-join-overview.html | Journey map + entry points mockup | — |
| docs/design/provider-join/provider-join-intake.html | Stage 1 intake mockup | — |
| docs/design/provider-join/provider-join-password.html | Stage 2 password mockup | — |
| docs/design/provider-join/provider-join-profile.html | Stage 3 profile mockup | — |
| docs/design/provider-join/provider-join-availability.html | Stage 4 availability mockup | — |
| docs/design/provider-join/provider-join-states.html | Terminal/abandon/resume/error states mockup | — |
| docs/design/provider-join/provider-join-mobile.html | Responsive single-column mockup | — |
| docs/tickets/TKT-050-provider-journey-impl.md | Parent Decision-log child-map row (append-only) | — |
| docs/tickets/README.md | Index row for TKT-050c (PM-owned index; status cell mirrored) | — |
| docs/sessions/2026-11-09.md | Session section for this cut | — |

## Risks / open questions

- New mockups supersede (do not delete) the TKT-044 provider pages; if a reader implements from
  `docs/design/onboarding/provider-*.html` they will build the pre-ADR-040 invite-first flow.
  Mitigation: the spec names the supersession explicitly; the legacy files are untouched per
  append-only history, so the pointer lives here, not in them.
- The built wizard's honest gaps (intake values lost on refresh; availability not a booking
  gate) are recorded as Q2/Q5 rather than designed away — if `product` rules otherwise, a build
  ticket follows; this design ticket does not change code.
- The `docs/tickets/README.md` index row is PM-owned; this lane adds it in the same commit and
  flags it for PM verification at close rather than assuming ownership.
