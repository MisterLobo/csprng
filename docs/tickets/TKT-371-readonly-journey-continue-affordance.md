<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-371 — Continue affordance on the readonly preconfigured journey steps

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, ux
- **Status:** draft
- **Responsible agent:** user (dispatch ruling owner) — until then, no agent implements
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); frontend-dev (build lane when dispatched); frontend-lead / frontend-testing (QA ladder when dispatched); devops-qa (doc-integrity FINAL at close); not-dispatched-until-user-rules
- **Created:** 2026-11-16
- **Created at HEAD:** `91e34c326fd0a554aa5e529b50c96d9c362057ac` (2026-11-16, measuring at cut)

> **Priority justification (P3).** Pure navigation-coherence defect on the market first-admin lane, user-reported at the 2026-11-16 live rehearsal: preconfigured readonly steps present no way forward ("there should be a skip/continue button if no input is needed eg for /tenant-onboard/organization everything is pre-configured and readonly so it should allow user to proceed anyway"). Not P2 (no money, no authz, no isolation, no data); not P4+ (the step is a hard dead-end for a legitimate user path).

## Goal

Every preconfigured, read-only market first-admin (`/tenant-onboard/*`, plus the `/settings/tenant` mirror ruled in scope) presents exactly one forward navigation affordance while `PRECONFIGURED_READONLY` is true — a **Continue** button that routes to the next journey step per the welcome checklist (`organization → team → billing → settings → complete`) — with **no writes of any kind**. When the flag flips false (per its own removal trigger), the absent save path returns in its place and Continue is never rendered for an editable form.

Pages and route targets (pinned; user ruling 2026-11-16 option "all readonly journey steps"):

| Page | When readonly | Continue → |
| --- | --- | --- |
| `apps/admin/src/app/tenant-onboard/organization/page.tsx` | yes | `/tenant-onboard/team?slug=<enc>` |
| `apps/admin/src/app/tenant-onboard/billing/page.tsx` | yes | `/tenant-onboard/settings?slug=<enc>` |
| `apps/admin/src/app/tenant-onboard/settings/page.tsx` | yes | `/tenant-onboard/complete?slug=<enc>` |
| `apps/admin/src/app/settings/tenant/page.tsx` | yes | `/tenant-onboard/complete?slug=<enc>` |

## Acceptance criteria

- [ ] **AC1 — organization.** While `PRECONFIGURED_READONLY` is true, `organization` renders a Continue control (`wzBtn wzBtnPrimary`, label `Continue`, `data-testid="continue-step"`, no form submit wiring) routing to `/tenant-onboard/team?slug=<encodeURIComponent(slug)>`. The no-op `Save organization` submit control is not rendered in the readonly render (flag-conditional); when the flag is false, the save control renders unchanged and Continue does not render.
- [ ] **AC2 — billing (read-only plan text).** The read-only plan page renders the same affordance routing to `/tenant-onboard/settings?slug=<enc>`. No plan mutation, no select, no link other than Continue.
- [ ] **AC3 — onboard settings.** The readonly-gated settings save (three readonly fields) is replaced in the readonly render by Continue routing to `/tenant-onboard/complete?slug=<enc>`; flag flip false restores the save path byte-visibly equivalent to HEAD.
- [ ] **AC4 — `/settings/tenant` mirror.** The readonly-gated general settings surface renders the same Continue pattern routing to `/tenant-onboard/complete?slug=<enc>`; flag flip false restores HEAD behavior.
- [ ] **AC5 — never a write.** `Continue` performs `router.push` only; no `tenantJourneyApi` call, no store write, no analytics, no new endpoint call of any kind on any of the four pages; `patchTenant` / any save leg is unreachable from Continue by construction (separate control, no shared handler).
- [ ] **AC6 — exact targets, local only.** Targets are exactly the four pinned local routes with the `slug` query param `encodeURIComponent`-ed; nothing external; nothing that changes other journey state; `settings/tenant`'s own `tenantId`-style param name matches the page's existing `slug` param convention (verified at fold — the page reads `slug`).
- [ ] **AC7 — specs.** One spec per touched page (`pages.spec.tsx` for the journey pages, mirror spec for `settings/tenant` if none exists): (i) flag true: Continue renders, `router.push` receives the exact target; (ii) flag true: zero `patchTenant` / zero API calls on click; (iii) flag false: Continue absent, save path present; existing suites green for all touched pages (58/58 payment suite untouched — this ticket never stages that file).
- [ ] **AC8 — gates.** jest suites green · `tsc --noEmit` 0 · eslint 0 on touched paths · doc-integrity FINAL exit 0 · `frontend-testing` PASS · `frontend-lead` A-floor review (UI-only, no money ⇒ standard strictness, not the money class) · session record + README mirror + `## Audit` grade row. No security co-review owed (no money, no authz, no PII, no wire change) — recorded here as a scoping ruling.

## Scope

In scope:
1. `apps/admin/src/app/tenant-onboard/organization/page.tsx` (+spec)
2. `apps/admin/src/app/tenant-onboard/billing/page.tsx` (+spec)
3. `apps/admin/src/app/tenant-onboard/settings/page.tsx` (+spec)
4. `apps/admin/src/app/settings/tenant/page.tsx` (+spec)
5. README index mirror + session record

Out of scope (never part of this ticket):
1. `/tenant-onboard/team` — editable by design; creates invitations; not a preconfigured readonly step.
2. `/tenant-onboard/complete` — terminal step of the welcome checklist; no next target exists; its outstanding-items CTA links (→ `/settings/tenant`) already discharge the forward path.
3. `/tenant-onboard/payment` — the money gate; handled by TKT-369 / TKT-370.
4. `/tenant-onboard/welcome` — already the overview/checklist; no form; the checklist links are its affordance.
5. Any change to `PRECONFIGURED_READONLY` semantics or its removal trigger; any save-path behavior change when the flag is false; any write leg exercised by Continue.
6. Any wire/DTO/proto change; any ops/core change; any redirect target outside the pinned local routes.
7. apps/web frozen lane; 5432; migration files; `.env`; the foreign `IN_WINDOW_STAGES 'active',` hunk (another lane's) — none of these files/pages are touched.

## Implementation details

- The discriminant is the existing `PRECONFIGURED_READONLY` import — no new env, no new store, no new user-prefs service; the render branches on the same constant the save path already guards on; the false branch must render HEAD byte-for-byte (screenshot-diff acceptable as evidence, plus spec flag-false case).
- Control: single `<button type="button" className={wzBtn + ' ' + wzBtnPrimary} data-testid="continue-step" onClick={() => router.push(…)}>Continue</button>`; placed in `wzField` where the save control sat; razor-thin markup difference between pages; no shared new module beyond what each page already imports (`useRouter` already imported on all four).
- Spec harness: extend the per-page existing specs if present; otherwise add to `pages.spec.tsx`-family harness (`@ts-nocheck` local-spec pattern); assert `mockRouter.push` got the exact target string with `encodeURIComponent(slug)` and that `mockCreateInvitation`/`tenantJourneyApi` mocks stay uncalled (prefer `jest.spyOn` zero-call assertions or mock-factory counters as existing suites do).
- Verify at fold that `settings/tenant` uses `slug` (not another param name) — code read at cut time shows `searchParams.get('slug')`; if it differs, the fold records it and routes the same `slug` through, fail-closed on mismatch.
- The welcome checklist remains the map; if a future step order changes, this table is re-pinned by a follow-up ruling — never silently re-routed.

## Notes

- 2026-11-16, user report at live rehearsal: "there should be a skip/continue button if no input is needed eg for /tenant-onboard/organization everything is pre-configured and readonly so it should allow user to proceed anyway". User ruling recorded at cut: option **"all readonly journey steps"** — this ticket's four-page perimeter (team and complete excluded as not-readonly / terminus; `/settings/tenant` mirror included per the ruling's explicit enumeration).
- The `PRECONFIGURED_READONLY` removal trigger (user ruling 2026-11-12): when product rules tenants may edit, flip to `false` and delete the notes from the pages — that flip is out of scope here; this ticket is entirely the `=== true` render.
- Related: TKT-316a (Slice A — these pages), TKT-353 (the readonly flag), TKT-369/TKT-370 (payment lane — disjoint).

## Verification

- [ ] per-page jest suites green (Continue present/routes; flag-false absence; zero-write)
- [ ] payment page suite untouched and green (this ticket never stages it)
- [ ] `tsc --noEmit` exit 0; eslint exit 0 on touched paths
- [ ] doc-integrity FINAL exit 0 at close
- [ ] README mirror + session record at close

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | jest suites (touched pages) + `tsc --noEmit` + eslint on touched paths; doc-integrity FINAL exit 0 | owed at close |
| (pending) | (pending) | **Code review (QA stage) — frontend-lead, `A` floor** (UI-only; not the money class) | owed at close — never the implementer |

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-16 | **Continue renders only when `PRECONFIGURED_READONLY === true`, replacing the dead no-op save control in that render** | The user's ask is "if no input is needed … allow proceed anyway" — a Continue that sits next to a no-op Save is a fork in the woods; the flag is the single existing discriminant for "no input needed"; the flag's false branch is HEAD unchanged, making the flip-trigger removal path a one-line delete. | Always-render Continue (rejected — strands the editable path into silent data skip); keep both controls (rejected — dead control below a live one; no signal which wins); wire Continue to the same no-op handler (rejected — fakes a save attempt path; Continue must never touch a write leg). |
| 2026-11-16 | **Route table pinned: organization→team · billing→settings · onboard settings→complete · /settings/tenant→complete; team and complete excluded** | Team creates invitations (a live write path — not a preconfigured step); complete is the welcome-checklist terminus with no next target (its outstanding items already link to /settings/tenant); `/settings/tenant` mirror ruled in scope explicitly by the user and routes to the journey terminus per the checklist map. | Team→billing (rejected — not readonly; breaks the editable path's natural Continue semantics); complete→dashboard (rejected — no defined terminus route exists at HEAD; nothing to pin to; the user can veto cheaply); organization→welcome (rejected — an overview, not the next step; the checklist's own link semantics point forward). |
