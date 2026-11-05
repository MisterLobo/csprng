<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Production front door + landing pages in apps/web (platform acquisition + tenant-local picker)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend
- **Status:** open
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-04
- **Linked sessions:** `docs/sessions/2026-11-04.md`

## Goal

Ship the production front door in `apps/web` as two acquisition/tenant surfaces (user ruling 2026-11-04): a platform acquisition landing at `/choose` carrying the shared marketing content from `docs/design/landing.html` with acquisition CTAs only, and a tenant-local audience picker rendered only after Host/tenant resolution, routing Consumer → C1/C2, Provider → P0/P1 join, and Org → B2 console/T1 — while leaving the `/` consumer-discovery route, the shared auth pages, and every tenant-scoped journey exactly as they are.

## Background / context

- Front-door mockups landed under [TKT-096](TKT-096-front-door-mockups.md) (`docs/design/front-door/README.md`): segmented org/provider/client picker, signed-out vs signed-in header, per-audience CTA → journey map. Mockups only — no production route exists. Per user ruling 2026-11-04 the segmented picker half of the mockup ports to the **tenant-local** surface, not to platform `/choose`; the platform surface keeps the mockup's marketing layer only.
- ADR-025 (accepted 2026-09-25): identity is per-(person,tenant) for C-side participants; C-side entry starts at the tenant channel with tenancy server-derived, never client-presented (§§1, 4). A platform-level audience picker would present tenant resolution as a client choice, which ADR-025 forbids in substance.
- Enrollment `Audience` (`apps/core/internal/authz/enrollment.go`): `EnrollmentAudience` is server-resolved from entry context (which app/form/route accepted the submission), never from a client field — `consumer` (self-serve via app slug → `c.consumer`), `independent` (self-serve in `ind_` scope), `org_provider` (invite token only). The tenant-local picker supplies the entry context; the platform landing supplies none.
- Plain-language copy constraint: [TKT-097](TKT-097-front-door-plain-language.md) (canonical terms, no tech jargon) governs all copy on the new route.
- Marketing landing source: `docs/design/landing.html` (copy from [TKT-046](TKT-046-cta-button-labels.md); hero + CTA cards + tenant section + footer).
- Consumer discovery at `/` is owned by [TKT-051b](TKT-051b-c-pages.md) (C1–C4 pages) and [TKT-106m](TKT-106m-c2-search-wiring.md) (`apps/web/src/app/page.tsx` + `apps/web/src/app/page-pipeline-demo.tsx`). This ticket must not replace it.
- Tenant journey T1: [TKT-049](TKT-049-tenant-journey-impl.md). Provider journeys P1–P3: [TKT-050](TKT-050-provider-journey-impl.md), [TKT-050a](TKT-050a-solo-provider-self-join-intake.md). Client journeys C1–C4: [TKT-051](TKT-051-client-journey-impl.md). All unchanged by this ticket.

## Scope

- In scope:
  - Platform acquisition landing `apps/web/src/app/choose/page.tsx` (plus its test file and any co-located, route-local client components under `apps/web/src/app/choose/` — nothing shared). Acquisition CTAs only, no audience picker, no `aria-pressed` segment control:
    - Find a Provider → `/`
    - Become a Provider → `/provider/join` (provider-type-select P0 target)
    - Start Free Trial → `/onboarding/organization`
    - Book a Demo → T1 sales placeholder (no route invented; see Implementation details)
  - Tenant-local audience picker at `apps/web/src/app/start/page.tsx`, rendered only after Host/tenant resolution (tenant comes from the Host, never from a client param): segmented Consumer / Provider / Org picker per `front-door.html` + `front-door-mobile.html`, responsive at 900px/640px breakpoints per the mockup conventions, routing:
    - Consumer → C1/C2 discovery/join (`/` on the tenant host)
    - Provider → P0 type-select + P1 join (`/provider/join`)
    - Org → B2 admin console / T1 wizard (`/onboarding/organization`)
    - Accept invitation → `/auth/provider-invite-accept`
    - Sign Up → `/auth/register` (tenant-channel register; entry supplies Audience)
  - Header states on both surfaces: signed-out (`Sign in` → `/auth/login` + `Get Started` anchor) and signed-in (per-audience console link: org admin → admin console, provider → provider dashboard, client → `/` discovery), per `docs/design/front-door/README.md` "Header states". The mockup's "Preview as" switcher is mockup-only and is NOT production UI.
  - Shared marketing landing content from `docs/design/landing.html` (hero, CTA cards, footer) carried onto the platform `/choose` page where it does not duplicate the `/` consumer-discovery surface. The tenant section of `landing.html` belongs to the tenant-local picker and is NOT carried onto `/choose`.
- Out of scope / non-goals:
  - `apps/web/src/app/page.tsx` and `apps/web/src/app/page-pipeline-demo.tsx` — untouched (TKT-051b/106m owned).
  - Auth pages `/auth/register`, `/auth/login` (and `/auth/provider-invite-accept`): shared, role-blind, no role field added, no route change (TKT-045/TKT-070 owned).
  - Tenant-scoped flows: T1 wizard (TKT-049), P1–P3 provider journeys (TKT-050/050a), C1–C4 client journeys (TKT-051) — unchanged.
  - Any backend, gateway, or `apps/core` change. Any new dependency.
- Scope boundary (consumed interfaces):

| Consumed interface | This ticket owns | Owning ticket owns (not this ticket) |
| --- | --- | --- |
| Platform acquisition CTAs (`/choose`) | The four `href` strings + labels: Find a Provider → `/`, Become a Provider → `/provider/join`, Start Free Trial → `/onboarding/organization`, Book a Demo → T1 sales placeholder | Target pages: `/` discovery (TKT-051b/106m), `/provider/join` P0/P1 (TKT-050/050a), T1 wizard (TKT-049) |
| Tenant-local picker (`/start`) | The three segments (Consumer/Provider/Org), the `href` strings into C1/C2, P0/P1, B2 console/T1, invite-accept, register; tenant comes from Host/tenant resolution only | Tenant resolution + Host routing + enrollment `Audience` resolution (backend/auth lanes; Audience is server-resolved from entry context per `enrollment.go`, never a client field); journey pages C1–C4 (TKT-051), P1–P3 (TKT-050/050a), T1 (TKT-049) |
| Session/header state | Fetches `GET /api/auth/session` (`fetch('/api/auth/session', { method: 'GET' })`, then `res.json()` → `authenticated`/`subject`/`roles`) to render the two header variants on both surfaces — the pattern in `apps/web/src/components/NavMenu.tsx:57` and `apps/web/src/app/dashboard/page.tsx:65`, served by the `GET` handler in `apps/web/src/app/api/auth/session/route.ts:103` | Session derivation server-side (the route handler reads the HttpOnly cookie and validates against the gateway; `authenticated`/`subject`/`roles` only, token never returned) (backend/auth lanes); neither surface changes how session state is derived |
| Mockup sources | Ports structure/copy from `docs/design/front-door/*` + `docs/design/landing.html` | The design files themselves (read-only inputs; TKT-096 owns them) |

  - A missing or changed target route is the owning ticket's work, not a reopen of this one.

## Implementation details

- File layout (committed): `apps/web/src/app/choose/page.tsx` (server component wrapper), `apps/web/src/app/choose/acquisition-ctas.tsx` (route-local CTA block, no segmented state), `apps/web/src/app/choose/page.spec.tsx` (jest tests), `apps/web/src/app/start/page.tsx` (tenant-local entry, renders only after Host/tenant resolution), `apps/web/src/app/start/tenant-picker.tsx` (client component for the segmented picker state), `apps/web/src/app/start/page.spec.tsx` (jest tests). No other production files.
- Acquisition-only contract (`/choose`): the four CTAs only; the page contains no `aria-pressed` segment control and no `href="/auth/register"` or `href="/auth/provider-invite-accept"` (those live on the tenant-local surface where entry supplies Audience).
- Tenant-local picker contract: three segment buttons labelled `Consumer`, `Provider`, `Org`; exactly one is `aria-pressed="true"` at a time; switching updates the visible per-audience card + its CTAs (Consumer: Find a Provider, Sign Up; Provider: Become a Provider, Accept invitation; Org: Start Free Trial, Book a Demo). Default selected segment: `Consumer` (discovery-first audience, matches `/`). Tenant identity comes from Host/tenant resolution; no client-supplied tenant param is read.
- CTA `href` values are pinned exactly as listed in Scope. Book a Demo renders as a link with `href="#"` and `data-placeholder="t1-sales-demo"` plus visible copy marking it sales-provisioned — no invented route, no `mailto:`.
- Auth pages stay role-blind: no role `<select>`/field is added anywhere; grep-verified in ACs.
- Copy: plain language per TKT-097; no new vocabulary. Palette/structure follows the mockup CSS variables (`--color-primary-600: #667eea` / `--color-primary-700: #764ba2`) via the app's existing Tailwind tokens, not a forked palette.
- Route names (chosen, frozen): `/choose` (platform acquisition) and `/start` (tenant-local, rendered only after Host/tenant resolution) — decided 2026-11-04, not proposed. Any rename requires a dated Decision-log row and re-pointing of the `href` anchor checks in the ACs in the same commit.
- Header/session pattern (both surfaces): `const res = await fetch('/api/auth/session', { method: 'GET' }); const session = (await res.json()) as { authenticated?: unknown; subject?: unknown; roles?: unknown };` — the pattern in `apps/web/src/components/NavMenu.tsx:57` and `apps/web/src/app/dashboard/page.tsx:65`, served by `GET` in `apps/web/src/app/api/auth/session/route.ts:103`. No other session-read mechanism; no token is read or stored client-side.
- Tenant-resolution guard clause (`/start`): the picker renders only after Host/tenant resolution — `apps/web/src/app/start/page.tsx` returns before rendering the picker while the tenant is unresolved (guard on the resolved tenant value, e.g. `if (!tenant) return null;`), and reads no client-supplied tenant param.
- Header variants (mechanical anchors): signed-out renders `Sign in` → `/auth/login` and a `Get Started` anchor; signed-in renders the per-audience console link (org admin → admin console, provider → provider dashboard, client → `/` discovery). CTA labels are pinned verbatim: `Find a Provider`, `Become a Provider`, `Start Free Trial`, `Book a Demo`, `Accept invitation`, `Sign Up`.

## Plan

1. Confirm frozen routes `/choose` (platform acquisition) and `/start` (tenant-local, after Host/tenant resolution) and the `GET /api/auth/session` fetch pattern for the header variants (frontend-dev).
2. Implement `apps/web/src/app/choose/page.tsx` + `acquisition-ctas.tsx` + `page.spec.tsx` and `apps/web/src/app/start/page.tsx` + `tenant-picker.tsx` + `page.spec.tsx` per Scope/Implementation details (frontend-dev).
3. QA gate (owner: frontend-testing + frontend-qa + frontend-lead): run the ticket's scoped suite with coverage (`npx jest src/app/choose src/app/start --coverage`), static analysis (`npx tsc --noEmit -p apps/web/tsconfig.json`, `npx eslint` on the choose + start paths), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | Cut as a single feature ticket (no phase children) | Design (TKT-096) + copy (TKT-097) already landed and accepted; this is one lane, one close bar — a route port, not a multi-slice feature. | Phase children: bureaucracy for a phase-sized mockup→build port (TEMPLATE exception). |
| 2026-11-04 | New route `/choose`; `/` untouched | `/` is the live consumer-discovery surface owned by TKT-051b/106m; replacing it would collide with those lanes and break C2. The picker is additive. | Replace `/` with the picker: rejected — destroys discovery, two lanes' in-flight work. |
| 2026-11-04 | Book a Demo = T1 sales placeholder (`href="#"`, `data-placeholder="t1-sales-demo"`) | No sales/demo route exists in the tree; inventing one would be a fabricated target. The placeholder is honest, grep-able, and its promotion is a named follow-up. | Inventing `/demo` or `mailto:`: fabricated route/target. |
| 2026-11-04 | `landing.html` tenant section superseded by the picker; hero/CTA-cards/footer carried only where non-duplicative | The tenant section answers the same org question as the org segment — carrying both duplicates. Hero/footer/CTA cards add the marketing layer discovery lacks. | Port `landing.html` whole: duplicates the picker and parts of `/`. |
| 2026-11-04 | Priority P3 | Enabling work on two accepted decisions (TKT-096 design, TKT-097 copy); nothing is broken or live-defective today. | P0–P2: no breach/defect/data risk. P4+: understates a decided, user-facing entry gap. |
| 2026-11-04 | Auth stays role-blind; no role field | [TKT-045](TKT-045-auth-login-pages.md) + [TKT-070](TKT-070-OPAUTH-full-layer.md) own auth; audience is now chosen on `/choose`, so a role field on register would duplicate the picker and re-couple auth to audience. | Role select on `/auth/register`: rejected (above). |
| 2026-11-04 | Commit HELD on gate-path-leak over foreign session content (recorded per concurrency protocol) | First commit attempt aborted by `pre-commit`: `scripts/gate-path-leak.mjs` flags [P2/P3/P5] at `docs/sessions/2026-11-04.md:601` — a TKT-307 dark/light lane's uncommitted section in the same session file. The lane's section is fine to land later, but the gate reads the working-tree file, so no `docs/` commit can pass hooks while it sits there. My staged hunks were verified clean in isolation (`git diff --cached`: ticket 130 lines, README 1 row, session 9 lines — my section only; README's foreign TKT-103b status flip excluded via hunk-scoped staging; a `git add --` sweep of the session file was caught and re-staged hunk-scoped). Bypassing hooks with `--no-verify` would commit red — forbidden. Hold stands until the darklight lane lands/retracts its session section. | Commit with `--no-verify`: rejected — bypasses the fail-closed hygiene gate. Waiting for a quiet tree: not an option for a subagent; hold + escalate instead. |
| 2026-11-04 | Re-scope picker from platform `/choose` to tenant-local picker after Host/tenant resolution (supersedes the platform-`/choose` picker rows above) | User ruling 2026-11-04: role selection (Consumer/Provider/Org) belongs on tenant-local pages where Host-resolved tenant context exists, not on the platform front door. ADR-025 §1 (per-(person,tenant) identity for C-side) and §4 (C-side entry starts at the tenant channel; tenancy is server-derived, never client-presented) make a platform picker a client-chosen tenancy, which the accepted identity model forbids in substance. The picker is therefore the tenant-local `/start` route; `/choose` keeps the marketing layer only. | Platform `/choose` picker (pre-amendment Scope): rejected — contradicts the ruling and ADR-025. Tenant-local page that also renders pre-resolution: rejected — the picker without a resolved tenant cannot supply entry context for Audience. |
| 2026-11-04 | Platform landing keeps acquisition CTAs only (Find a Provider, Become a Provider, Start Free Trial, Book a Demo into T1) | Enrollment `Audience` is server-resolved from entry context — which app/form/route accepted the submission — never from a client field (`apps/core/internal/authz/enrollment.go`); the platform surface has no tenant channel and no invite token, so it cannot resolve an Audience. Acquisition CTAs preserve the marketing purpose without implying a role choice. Sign Up + Accept invitation move to the tenant-local picker, where the entry resolves Audience from tenant channel + invite token. | Keeping Sign Up / Accept invitation on `/choose`: rejected — they are Audience-bearing enrollments with no platform entry context. Keeping the six pre-amendment CTAs everywhere: rejected — duplicates the picker and re-couples auth to audience, the exact defect the cut-time role-blind decision removed. |
| 2026-11-04 | Promotion pass 2 fix: row 89 superseded — its premise ("audience is now chosen on /choose") is stale; role-blind auth stands because audience is chosen on the tenant-local `/start` picker, not on `/choose` | The 2026-11-04 re-scope moved audience selection off `/choose` to `/start`, so row 89's stated reason no longer describes the tree. The conclusion (no role field on auth) is unchanged; only the premise is corrected, so this row supersedes row 89's reasoning, not its outcome. | Keeping row 89 verbatim: a stale premise in a live decision log invites a future lane to "restore" the platform picker. |
| 2026-11-04 | Entry CTA map split: Consumer → C1/C2, Provider → P0/P1 join, Org → B2 console/T1 (boundary table rewritten; ACs re-pinned mechanically) | The split matches ADR-025's door structure (consumer self-serve join, independent/provider join via P0/P1, org-admin enroll per tenant via B2 invite + T1 wizard) and keeps this ticket's ownership to `href` strings + labels; tenant resolution, Audience resolution, and every journey page stay with their owning tickets (Boundary table). AC bars are re-pinned to the new paths/hrefs with the same mechanical form (exact greps, jest/tsc/eslint, doc gates) so the TKT-258 pre-flight can run them unchanged. | Keeping the pre-amendment CTA map verbatim: rejected — it encodes a platform picker that no longer exists. Adding non-mechanical ACs (eyeball checks): rejected — violates the AC standard (one checkable outcome per AC, exact command + expected output/exit). |
| 2026-11-04 | Promotion pass 3 fix (1): AC1 split to AC1a-d, one file per AC; AC14 retired as duplicate of AC5 | TEMPLATE AC standard rule 1 (one checkable outcome per AC; an AC needing "and" is split) — a 4x `test -f` conjunction passes/fails as a block, so a missing file cannot be localised. AC1a-d keep the original AC2-AC28 numbers stable, so historical Audit references to AC2-AC28 remain valid; AC14 repeated AC5's exact placeholder grep (choose files only, a strict subset of AC14's four-file grep), so keeping it double-counted one outcome — retired, not renumbered, to preserve the AC15-AC28 references. | Compound AC1 kept as one bar: rejected — violates rule 1. Renumbering AC15-AC28 down after deleting AC14: rejected — breaks every historical Audit/Decision reference to those numbers. |
| 2026-11-04 | Promotion pass 3 fix (2): AC6/AC7/AC15/AC17 restated as grep exit 1 / no output | grep exits 1 when it finds no matches (exit 0 = match, 2 = error); "returns 0" / "returns 0 matches" misstates the pass bar — a pre-flight runner checking for exit 0 would record a false RED, and `grep -c` printing 0 is not exit 0. AC6 (`grep -c`) now expects exit 1 with every file count 0; AC7/AC15 (`grep -rn`) expect exit 1 with no output; AC17's pipeline expects the final `grep -iv` to exit 1 with no output (the pipeline's exit is the last command's). A runner can now check exit code + output mechanically. | Leaving "returns 0": rejected — false pass bar. Rewriting the greps with `!` negation or `|| true`: rejected — changes the probe instead of correcting the stated expectation, and hides grep errors (exit 2). |
| 2026-11-04 | Promotion pass 3 fix (3): AC16 re-scoped from `git diff --exit-code "$(git merge-base HEAD origin/main)"` to `git status --porcelain -- <out-of-scope paths>` on the uncommitted tree | The merge-base delta measures the whole branch against `origin/main`, not this slice — in a shared tree it conflates every foreign lane's branch commits and can never pass/fail on this ticket's own delta, while the slice itself is uncommitted (draft, commit HELD). `git status --porcelain` scoped to exactly the out-of-scope paths (`page.tsx`, `page-pipeline-demo.tsx`, `app/auth/`) measures this slice's uncommitted tree: exit 0 + no output proves the slice did not touch them, and a pass is runnable pre-impl. Committed-branch drift on those paths is not this AC's question — it is graded at QA against the landing commits. | Merge-base diff kept: rejected — measures other lanes' commits, not this slice. `git diff HEAD -- <paths>`: rejected — misses staged changes and untracked auth files; `status --porcelain` covers staged, unstaged, and untracked in one outcome. |
| 2026-11-04 | Promotion pass 3 fix (4): AC25/AC27/AC28 labelled vacuous green pre-impl in Verification | `tsc` on a tree with no choose/start files, the doc-integrity gate, and ticket-uniqueness all pass today without the feature existing — green now proves nothing about delivery, so presenting them as evidence would be a vacuous pass. They stay as ACs (real gates at QA/close) but Verification now labels them vacuous-green pre-impl, so no reader mistakes the current exit 0 for feature evidence. | Deleting the three ACs: rejected — they are genuine QA/close gates, just not evidence yet. Leaving them unlabelled: rejected — the exact vacuous-green defect the TKT-258 pre-flight exists to catch. |
| 2026-11-04 | Promotion pass 3 fix (5): Verification labelled AC16/AC17 guard-green pre-impl alongside AC25/AC27/AC28 vacuous (supersedes the "All other ACs are RED pre-impl" sentence in Verification) | AC16 (`git status --porcelain` on out-of-scope paths) and AC17 (role grep on the existing register page) pass today because the tree is untouched there — verified exit 0/no-output and grep exit 1/no-output respectively pre-impl. They are guard ACs: their green proves only that this slice has not yet touched out-of-scope paths, not that the feature exists. The prior sentence claimed every non-vacuous AC was RED, which is false for these two, so the pre-flight would mislabel two passing guards. They are now labelled guard-green pre-impl (a distinct class from the vacuous-green AC25/AC27/AC28: guards are expected to stay green and go red only on scope drift). | Calling AC16/AC17 RED: rejected — factually false, verified above. Deleting them: rejected — they are the slice's scope-drift guards and must stay runnable at QA. |
| 2026-11-04 | Promotion pass 3 fix (6): AC14 restored as the `/start`-side Book a Demo placeholder check (supersedes the "AC14 retired as duplicate of AC5" outcome in fix (1) above; that row is left untouched per append-only) | Retirement was wrong on coverage: AC5 greps only the two `/choose` files, while the pre-retirement AC14 grepped four files including both `/start` files — AC5 is a strict subset of AC14, not its duplicate. Implementation places Book a Demo on both surfaces (Scope: `/choose` four CTAs; tenant-local picker contract: Org segment carries Book a Demo), so retiring AC14 dropped the only placeholder check on the `/start` side and an implementer could ship `/start`'s Org Book a Demo as a real or missing link undetected. AC14 is restored in its original number with a narrower, single-outcome form (start files only, `data-placeholder="t1-sales-demo"` ≥ 1), so AC5 + AC14 together equal the original four-file coverage without double-counting and without renumbering AC15+. | Keeping AC14 retired: rejected — drops `/start` placeholder coverage the Implementation contract requires. Restoring the original four-file AC14 verbatim: rejected — one AC, one outcome; the four-file conjunction overlaps AC5 and re-introduces the double-count. Recording the coverage drop as intentional: rejected — no reason exists to ship the Org placeholder unguarded. |
| 2026-11-05 | Promoted from draft to open: promotion pre-flight reports ACCEPT on both lanes (technical lane grade B, 0 blockers; lifecycle lane 0 blockers) | The ticket fixes are done and both pre-flight legs clear the bar: the technical lane accepted at grade B with zero blockers and the lifecycle lane accepted with zero blockers, so the draft → open promotion is warranted; no blocker remains that requires holding the ticket in draft. | Keeping the ticket in draft: rejected — would stall ready implementation work despite two ACCEPT verdicts. Promoting without recording the verdicts: rejected — the decision log must carry the both-lane ACCEPT record |

## Acceptance criteria

<!-- AC STANDARD: one checkable outcome per AC; exact command + expected output/exit. No eyeball checks. -->

- [ ] AC1a — Route file exists: `test -f apps/web/src/app/choose/page.tsx` → exit 0.
- [ ] AC1b — Route-local CTA block exists: `test -f apps/web/src/app/choose/acquisition-ctas.tsx` → exit 0.
- [ ] AC1c — Tenant-local entry exists: `test -f apps/web/src/app/start/page.tsx` → exit 0.
- [ ] AC1d — Route-local picker exists: `test -f apps/web/src/app/start/tenant-picker.tsx` → exit 0.
- [ ] AC2 — `/choose` links Become a Provider: `grep -c 'href="/provider/join"' apps/web/src/app/choose/page.tsx apps/web/src/app/choose/acquisition-ctas.tsx` returns ≥ 1.
- [ ] AC3 — `/choose` links Start Free Trial: `grep -c 'href="/onboarding/organization"' apps/web/src/app/choose/page.tsx apps/web/src/app/choose/acquisition-ctas.tsx` returns ≥ 1.
- [ ] AC4 — `/choose` links Find a Provider: `grep -c 'href="/"' apps/web/src/app/choose/page.tsx apps/web/src/app/choose/acquisition-ctas.tsx` returns ≥ 1.
- [ ] AC5 — `/choose` carries the Book a Demo placeholder: `grep -c 'data-placeholder="t1-sales-demo"' apps/web/src/app/choose/page.tsx apps/web/src/app/choose/acquisition-ctas.tsx` returns ≥ 1.
- [ ] AC6 — `/choose` has no picker segment control: `grep -c 'aria-pressed' apps/web/src/app/choose/page.tsx apps/web/src/app/choose/acquisition-ctas.tsx` -> grep exit 1 (no matches), every file count 0.
- [ ] AC7 — `/choose` has no Audience-bearing CTAs: `grep -rn 'href="/auth/register"\|href="/auth/provider-invite-accept"' apps/web/src/app/choose/` -> grep exit 1, no output.
- [ ] AC8 — `/start` links Provider join: `grep -c 'href="/provider/join"' apps/web/src/app/start/page.tsx apps/web/src/app/start/tenant-picker.tsx` returns ≥ 1.
- [ ] AC9 — `/start` links Org onboarding: `grep -c 'href="/onboarding/organization"' apps/web/src/app/start/page.tsx apps/web/src/app/start/tenant-picker.tsx` returns ≥ 1.
- [ ] AC10 — `/start` links Accept invitation: `grep -c 'href="/auth/provider-invite-accept"' apps/web/src/app/start/page.tsx apps/web/src/app/start/tenant-picker.tsx` returns ≥ 1.
- [ ] AC11 — `/start` links Sign Up: `grep -c 'href="/auth/register"' apps/web/src/app/start/page.tsx apps/web/src/app/start/tenant-picker.tsx` returns ≥ 1.
- [ ] AC12 — `/start` picker uses `aria-pressed`: `grep -c 'aria-pressed' apps/web/src/app/start/page.tsx apps/web/src/app/start/tenant-picker.tsx` returns ≥ 1.
- [ ] AC13 — `/start` segment labels pinned: `grep -rn 'Consumer\|Provider\|Org' apps/web/src/app/start/tenant-picker.tsx` returns ≥ 3 matches.
- [ ] AC14 — `/start` carries the Book a Demo placeholder: `grep -c 'data-placeholder="t1-sales-demo"' apps/web/src/app/start/page.tsx apps/web/src/app/start/tenant-picker.tsx` returns ≥ 1.
- [ ] AC15 — No invented sales/demo route: `grep -rn 'href="/demo"\|href="/sales"' apps/web/src/app/choose/ apps/web/src/app/start/` -> grep exit 1, no output.
- [ ] AC16 — `/` + auth untouched by this slice (uncommitted tree, slice-scoped): `git status --porcelain -- apps/web/src/app/page.tsx apps/web/src/app/page-pipeline-demo.tsx apps/web/src/app/auth/` → exit 0, no output.
- [ ] AC17 — Auth role-blind: `grep -rn 'role' apps/web/src/app/auth/register/page.tsx | grep -iv 'aria-role\|role="alert"\|role="status"'` -> final grep exit 1, no output.
- [ ] AC18 — Header session fetch pattern: `grep -rn "fetch('/api/auth/session'" apps/web/src/app/choose/ apps/web/src/app/start/` returns ≥ 1 match.
- [ ] AC19 — Signed-out header variant: `grep -rn 'Sign in' apps/web/src/app/choose/ apps/web/src/app/start/` returns ≥ 1 match.
- [ ] AC20 — Signed-in header variant: `grep -rni 'dashboard\|console' apps/web/src/app/choose/ apps/web/src/app/start/` returns ≥ 1 match.
- [ ] AC21 — CTA labels pinned verbatim: `grep -rn 'Find a Provider\|Become a Provider\|Start Free Trial\|Book a Demo\|Accept invitation\|Sign Up' apps/web/src/app/choose/ apps/web/src/app/start/ | wc -l` returns ≥ 6.
- [ ] AC22 — Tenant-resolution guard clause: `grep -c 'if (!tenant' apps/web/src/app/start/page.tsx` returns ≥ 1.
- [ ] AC23 — Default segment is Consumer: `grep -c "useState('Consumer')\|useState(\"Consumer\")" apps/web/src/app/start/tenant-picker.tsx` returns ≥ 1.
- [ ] AC24 — Picker + landing tests (cwd `apps/web`): `cd apps/web && npx jest src/app/choose src/app/start --silent` → exit 0 and output contains `Tests:` with 0 failed.
- [ ] AC25 — Types clean (cwd repo root): `cd "$(git rev-parse --show-toplevel)" && npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0.
- [ ] AC26 — Lint clean (cwd repo root): `cd "$(git rev-parse --show-toplevel)" && npx eslint apps/web/src/app/choose apps/web/src/app/start` → exit 0, 0 problems.
- [ ] AC27 — Doc gate: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, REGRESSION count 0.
- [ ] AC28 — Ticket uniqueness: `node scripts/gate-ticket-uniqueness.mjs` → exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
cd apps/web && npx jest src/app/choose src/app/start --silent  → <exit 0 + Tests: N passed>
cd "$(git rev-parse --show-toplevel)" && npx tsc --noEmit -p apps/web/tsconfig.json  → <exit 0>
cd "$(git rev-parse --show-toplevel)" && npx eslint apps/web/src/app/choose apps/web/src/app/start  → <exit 0, 0 problems>
node scripts/gate-doc-integrity.mjs --quiet  → <exit 0, REGRESSION 0>
node scripts/gate-ticket-uniqueness.mjs  → <exit 0>
```

**Vacuous-green labels (pre-impl): AC25 (tsc), AC27 (doc gate), AC28 (ticket uniqueness) — VACUOUS.** Each passes on the current tree with no `choose`/`start` implementation existing, so its exit 0 is not evidence this ticket is delivered. They become meaningful only after the implementation lands and are re-run at the QA gate; until then they are labelled vacuous, not green evidence. **Guard-green labels (pre-impl): AC16 (`git status --porcelain` on out-of-scope `page.tsx`/`page-pipeline-demo.tsx`/`app/auth/` — verified exit 0, no output) and AC17 (role grep on the existing register page — verified final grep exit 1, no output) — GUARD-GREEN.** These pass today because the tree is untouched on those paths; their green proves only that this slice has not drifted into out-of-scope scope, not that the feature exists. They are a distinct class from the vacuous-green ACs above: a guard is expected to stay green and go red only on scope drift. All other ACs are RED pre-impl (absent files / no matches) as expected at draft.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | project-manager | Ticket cut: this file + index row + session section | draft; AC1–AC10 defined with command pass bars |
| 2026-11-04 | project-manager | Amendment (user ruling + ADR-025 + enrollment Audience): picker platform `/choose` → tenant-local `/start` after Host/tenant resolution; platform acquisition-only CTAs; boundary table + AC1–AC13 re-pinned mechanically | draft, still uncommitted; commit HELD on gate-path-leak foreign hunk at `docs/sessions/2026-11-04.md:601` (tree left unstaged; foreign lane hunks untouched) |
| 2026-11-04 | project-manager | Promotion pass 2 HOLD fix: cwd-pinned AC9/AC10/AC11-equivalents (now AC24–AC26) + Verification block; explicit `GET /api/auth/session` pattern (NavMenu.tsx:57, dashboard/page.tsx:65, route.ts GET); TKT-046 attribution fixed to `TKT-046-cta-button-labels.md`; `design` tag removed; compound ACs split (AC1–AC28 single-outcome); AC16 diffs against `$(git merge-base HEAD origin/main)`; new mechanical ACs AC18–AC23 (session fetch, header variants, CTA labels, guard clause, default-Consumer); routes `/choose` + `/start` frozen; row-89 supersession row appended | draft, still uncommitted; commit HELD on gate-path-leak foreign hunk at `docs/sessions/2026-11-04.md:601` (tree left unstaged; foreign lane hunks untouched) |
| 2026-11-04 | project-manager | Promotion pass 3 HOLD fix: AC1 split AC1a-d; AC14 retired (duplicate of AC5); AC6/AC7/AC15/AC17 grep exit-1 semantics; AC16 re-scoped to `git status --porcelain` on out-of-scope paths (uncommitted slice); AC25/AC27/AC28 labelled vacuous green pre-impl in Verification | draft, still uncommitted; commit HELD on gate-path-leak foreign hunk at `docs/sessions/2026-11-04.md:601` (tree left unstaged; foreign lane hunks untouched) |
| 2026-11-04 | project-manager | Promotion pass 3 second HOLD fix: Verification "All other ACs are RED pre-impl" corrected — AC16/AC17 labelled guard-green pre-impl alongside AC25/AC27/AC28 vacuous; AC14 restored as the `/start`-side Book a Demo placeholder check (AC5 is a subset of the original four-file AC14, so retirement dropped `/start` coverage) | draft, still uncommitted; commit HELD on gate-path-leak foreign hunk at `docs/sessions/2026-11-04.md:601` (tree left unstaged; foreign lane hunks untouched) |
| 2026-11-05 | project-manager | Promotion to open: Status draft → open; promotion pre-flight ACCEPT (technical lane grade B, 0 blockers; lifecycle lane 0 blockers); index row mirrored to open | open; no AC boxes checked |

## Files touched (TKT-308)

| Date | Path | Description | Commit |
| ---- | ---- | ----------- | ------ |
| 2026-11-04 | `docs/tickets/TKT-308-front-door-landing-pages.md` | This ticket (cut) | (this cut's commit) |
| 2026-11-04 | `docs/tickets/README.md` | Index row for TKT-308 | (this cut's commit) |
| 2026-11-04 | `docs/sessions/2026-11-04.md` | Session section for this cut | (this cut's commit) |
| 2026-11-04 | `docs/tickets/TKT-308-front-door-landing-pages.md` | Amendment: tenant-local picker re-scope (supersedes platform-`/choose` picker in Scope/Implementation/ACs) | (amendment commit, HELD) |
| 2026-11-04 | `docs/tickets/README.md` | Index row description updated for the re-scope | (amendment commit, HELD) |
| 2026-11-04 | `docs/tickets/TKT-308-front-door-landing-pages.md` | Promotion pass 2 HOLD fixes: cwd pinning, session-fetch pattern, TKT-046 link, tag removal, AC splits + new mechanical ACs, frozen routes, row-89 supersession | (fix commit, HELD) |
| 2026-11-04 | `docs/tickets/README.md` | Index row tags `frontend, design` → `frontend` (build ticket: area tags only) | (fix commit, HELD) |
| 2026-11-04 | `docs/tickets/TKT-308-front-door-landing-pages.md` | Promotion pass 3 HOLD fixes: AC1a-d split, AC14 dedupe, grep exit-1 semantics (AC6/AC7/AC15/AC17), slice-scoped AC16, vacuous-green labels (AC25/AC27/AC28) in Verification | (fix commit, HELD) |
| 2026-11-04 | `docs/tickets/TKT-308-front-door-landing-pages.md` | Promotion pass 3 second HOLD fix: AC16/AC17 labelled guard-green pre-impl in Verification; AC14 restored as `/start`-side Book a Demo placeholder check; pre-flight range updated to AC2–AC15, AC16–AC28 | (fix commit, HELD) |

## Risks / open questions

- **Route names**: `/choose` (platform acquisition) and `/start` (tenant-local) are chosen and frozen (2026-11-04); a rename re-points the AC anchor checks in the same commit (Decision-log row required).
- **Tenant resolution**: the tenant-local picker assumes Host/tenant resolution already landed (backend/auth lane); if it has not, the picker renders nothing tenant-specific and the gap is recorded here (link contract lives in Scope boundary).
- **Sales demo target**: the Book a Demo placeholder needs a real destination (sales flow owned by T1, TKT-049 lineage) — tracked as a follow-up, not this ticket's AC.
- **Signed-in header close bar**: the per-audience console hrefs depend on the `GET /api/auth/session` fetch pattern + console/dashboard routes; if a target route does not exist, the CTA still links per the pinned map and the gap is recorded here (link contract lives in Scope boundary).
- **Pre-flight**: draft-ticket promotion loop (TKT-258) must run AC1a–AC1d, AC2–AC15, AC16–AC28 mechanically before dispatch (AC14 restored as the `/start`-side Book a Demo placeholder check; AC5 + AC14 together cover the original four-file placeholder grep without double-counting); any bar that cannot be run as written is a pre-flight finding, not a waiver.
