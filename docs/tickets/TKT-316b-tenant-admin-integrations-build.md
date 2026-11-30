<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant-admin onboard — Slice B integrations build (index/Stripe/Calendar/generic, config UI only)

- **Type:** feature
- **Priority:** P4
- **Tags:** frontend, security
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer — 102f9caeb, b89e6361b); frontend-qa (QA PASS reported 2026-11-12 — verdict never committed in-tree; see Audit); frontend-lead (closer — review + close, 2026-11-12)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`, `docs/sessions/2026-11-12.md`

## Goal

Configuration-only UI for the four integrations pages (index, Stripe, Calendar, generic) exists in `apps/admin` on the tenant origin: secrets are masked, no plaintext secret is stored or transmitted, webhook URLs are displayed, and every backend interaction is explicitly stubbed — there is no integration backend wiring in this slice.

## Background / context

- Parent: [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) (family governor; this ticket is build Slice B, a child of TKT-316). Mockup slice source: [TKT-312](TKT-312-tenant-admin-integrations-mockups.md) (design-only) and the spec's Integrations extension in [tenant-admin-onboard-spec.md](../design/tenant-admin-onboard/tenant-admin-onboard-spec.md).
- Corpus facts the design rests on (spec, with sources): Stripe is the only adopted payment provider (ADR-008); deposit = manual-capture PaymentIntent; live keys rotate into the platform secret store at cutover under TKT-156c ownership. No ops API for integration configuration exists in the frozen tenant-journey client (`apps/admin/src/lib/tenant-journey/api.ts`) — verified at cut time: the client exposes tenant/invitation/status endpoints only.
- Perimeter: same as Slice A — `b2.org_admin`, tenant session, tenant origin, under the `/tenant-onboard` gate (Slice A, TKT-316a, owns the gate; this slice's routes live beneath it). Secrets masked, never plaintext (mockup rule, inherited).

## Scope

- In scope:
  - Four routes under `apps/admin/src/app/tenant-onboard/integrations/`: index (`page.tsx`), `stripe`, `calendar`, `generic` (each `page.tsx`), following the Slice A page conventions and `wizard-ui` classes.
  - Masked-secret inputs (password fields, reveal-on-explicit-action only), webhook URL display, connect/disconnect and test-webhook buttons rendered in their stubbed state.
- Out of scope / non-goals:
  - Any backend wiring: no fetch to ops/core, no new endpoint, no secret persistence (no localStorage/sessionStorage/cookie write of any secret value), no Stripe/Calendar provider SDK, no OAuth flow.
  - Live Stripe mode selection and any real provider selection for the generic slot (TKT-156c / future provider ticket, per spec).
  - Calendar sync execution and availability logic (display of settings only).

### Per-interface boundary table

| Interface | This slice's half | Owner of the other half |
| --------- | ----------------- | ----------------------- |
| Tenant session gate (`/tenant-onboard`) | Pages render beneath the gate; no gate logic owned here | TKT-316a (Slice A) owns `middleware.ts` and the prefix |
| Frozen tenant-journey client | Not used: no tenant field is read or written by integrations pages (timezone for Calendar comes from Slice A's settings page, not refetched here) | TKT-277d contract (frozen) |
| Stripe backend (accounts, keys, webhooks, capture, payouts) | Config UI only: masked fields, mode display (test pre-configured), webhook URL display, stubbed buttons | Stripe adapter/cutover tickets TKT-156b/TKT-156c; ops payment endpoints (future) |
| Calendar backend (sync, visibility) | Config UI only: Add-to-Calendar toggles, sync/visibility/timezone display, all stubbed | Calendar/bookings backend (TKT-307 family); sync engine ticket (future) |
| Secret storage | None in this slice: values live only in component state for the session, never persisted or sent | Platform secret store (OpenBao Transit), TKT-156c cutover |
| Webhook URL | Displayed string derived from `opsBase()` (`NEXT_PUBLIC_OPS_URL`) + `/v1/...` path pattern, marked as display-only | Ops webhook ingress (TKT-156b, verify-first + `event.id` dedup) |

## Implementation details

- Routes: `apps/admin/src/app/tenant-onboard/integrations/page.tsx` (index cards with connected/not-connected status, all statuses from static mock state labeled stub), `.../stripe/page.tsx`, `.../calendar/page.tsx`, `.../generic/page.tsx`. Client components, no data fetching anywhere in the slice (`fetch(` count in added files = 0).
- Stripe page fields (from mockup): mode display (test, pre-configured, not editable), masked connected account, masked publishable/secret keys (`type="password"`, `autoComplete="off"`, reveal toggle that only flips input type and never logs), webhook endpoint URL (read-only text from `opsBase()` + `/v1/stripe/webhook`, labeled display-only), masked signing secret, deposit/capture (manual-capture note), payout/settlement selects, connect/disconnect + test-webhook buttons (disabled or click → stub notice; no network call).
- Calendar page fields: Google/Apple/Outlook Add-to-Calendar toggles (component state), availability sync selects, public-slots-only visibility display, timezone display (read-only text "from Settings", no refetch).
- Generic page: pattern examples only (email/SMTP, analytics), every undecided item carries a visible `VERIFY` marker; no provider is selected, no fields beyond the pattern shown.
- Secret hygiene (committed, not aspirational): no `localStorage`/`sessionStorage`/`document.cookie` write in any added file; no secret value in any URL, log, or error string; inputs cleared on unmount not required but values never leave component state. Stub notice: every action button's handler shows an inline "Not connected — backend wiring is out of scope for this slice (TKT-316b)" message and performs no fetch.
- Index statuses: static `not connected` for all, labeled mock/stub; never derived from any API.

## Plan

1. Build the four pages per the field tables above, reusing `wizard-ui` classes and Slice A conventions; no fetch, no storage writes.
2. Add Jest specs under `apps/admin/src/app/tenant-onboard/integrations/` covering: masked input types, no fetch call, no storage write, webhook URL display, VERIFY markers on generic page, stub-notice handlers, index statuses labeled stub.
3. QA gate (owner: testing + QA agents + team lead): run the scoped suite with coverage (`cd apps/admin && npx jest --runInBand --coverage`), static analysis (`npx tsc --noEmit` from `apps/admin`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | Config UI only; buttons stub-noticed, zero fetch in the slice | No integration-config endpoint exists in the frozen client, and inventing one would be a new contract owned by no ticket; the spec's handoff assigns live mode/provider selection to TKT-156c/future tickets. A UI that cannot transmit a secret cannot leak one. | Wiring to a guessed `/v1/integrations` path (rejected: contract invention; would fail honestly at best and silently at worst). |
| 2026-11-05 | Secrets kept in component state only, never persisted | The corpus puts live-key storage in the platform secret store at cutover (TKT-156c); browser persistence of a tenant Stripe secret would be plaintext storage on the client, a security defect per house rules. | localStorage "remember this key" (rejected: plaintext secret storage, forbidden). |
| 2026-11-05 | Webhook URL displayed from `opsBase()` + path pattern, labeled display-only | The ops webhook ingress path is established by TKT-156b; displaying the derived URL lets the tenant configure the provider side now, while the label prevents it being mistaken for a verified endpoint. | Hardcoded production webhook host (rejected: env-specific value in code; `opsBase()` is the established seam). |
| 2026-11-05 | Generic slot shows pattern examples with VERIFY markers, no provider selected | The spec fixes no provider for the generic slot; displaying examples with VERIFY markers preserves the pattern without implying adoption. | Picking SMTP/analytics as the provider (rejected: that's a provider ticket's decision, not a UI slice's). |

## Acceptance criteria

- [x] AC1 — Routes exist: `test -f apps/admin/src/app/tenant-onboard/integrations/page.tsx && test -f apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx && test -f apps/admin/src/app/tenant-onboard/integrations/calendar/page.tsx && test -f apps/admin/src/app/tenant-onboard/integrations/generic/page.tsx && echo routes-ok` prints `routes-ok`.
- [x] AC2 — Zero network calls: `grep -rn "fetch(" apps/admin/src/app/tenant-onboard/integrations/ | wc -l` prints `0`.
- [x] AC3 — Zero secret persistence: `grep -rni "localStorage\|sessionStorage\|document.cookie" apps/admin/src/app/tenant-onboard/integrations/ | wc -l` prints `0`.
- [x] AC4 — Secrets masked: `grep -c 'type="password"' apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx` prints `>= 2` and `grep -c 'autoComplete="off"' apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx` prints `>= 2`.
- [x] AC5 — Webhook URL displayed: `grep -c "opsBase()" apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx` prints `>= 1` and `grep -c "/v1/stripe/webhook" apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx` prints `>= 1`.
- [x] AC6 — Stub notices present: `grep -rln "out of scope for this slice" apps/admin/src/app/tenant-onboard/integrations/ | wc -l` prints `4`.
- [x] AC7 — Generic VERIFY markers: `grep -c "VERIFY" apps/admin/src/app/tenant-onboard/integrations/generic/page.tsx` prints `>= 1`.
- [x] AC8 — No provider SDK: `grep -rni "stripe(\|@stripe\|googleapis\|oauth" apps/admin/src/app/tenant-onboard/integrations/ | wc -l` prints `0`.
- [x] AC9 — Scoped tests green: `(cd apps/admin && npx jest --runInBand src/app/tenant-onboard/integrations)` exits `0`.
- [x] AC10 — Typecheck green: `(cd apps/admin && npx tsc --noEmit)` exits `0`.
- [ ] AC11 — Doc-integrity gate green (DEFERRED to devops-qa — see ## AC waivers): `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION 0`.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |
| AC11 | The doc-integrity gate is devops-qa's final read-only gate and runs AFTER the code review in the pipeline; the dispatching Supervisor's brief explicitly deferred AC11 to devops-qa for this ticket. Verification is real and tracked — it is not waived, it is moved to the named follow-up (devops-qa run of `node scripts/gate-doc-integrity.mjs --quiet`, expected REGRESSION 0) that closes the QA gate for this ticket. | frontend-lead (closer); deferral directed by the dispatching Supervisor | 2026-11-12 |

## Verification

```bash
test -f apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx && echo routes-ok  → routes-ok
grep -rn "fetch(" apps/admin/src/app/tenant-onboard/integrations/ | wc -l  → 0
grep -rni "localStorage\|sessionStorage\|document.cookie" apps/admin/src/app/tenant-onboard/integrations/ | wc -l  → 0
grep -c 'type="password"' apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx  → >= 2
(cd apps/admin && npx jest --runInBand src/app/tenant-onboard/integrations)  → exit 0
(cd apps/admin && npx tsc --noEmit)  → exit 0
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION 0
```

## Verification evidence — 2026-11-12 (closer re-review, verbatim)

Commands re-run by the closing frontend-lead against HEAD 1fe9cf6c2 (greps verbatim; jest/tsc/eslint cited from the reported QA run, not re-executed):

```
$ test -f apps/admin/src/app/tenant-onboard/integrations/page.tsx && test -f apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx && test -f apps/admin/src/app/tenant-onboard/integrations/calendar/page.tsx && test -f apps/admin/src/app/tenant-onboard/integrations/generic/page.tsx && echo routes-ok
routes-ok
$ grep -rn "fetch(" apps/admin/src/app/tenant-onboard/integrations/ | wc -l
0
$ grep -rni "localStorage\|sessionStorage\|document.cookie" apps/admin/src/app/tenant-onboard/integrations/ | wc -l
0
$ grep -c 'type="password"' apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx
2
$ grep -c 'autoComplete="off"' apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx
3
$ grep -c "opsBase()" apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx
1
$ grep -c "/v1/stripe/webhook" apps/admin/src/app/tenant-onboard/integrations/stripe/page.tsx
1
$ grep -rln "out of scope for this slice" apps/admin/src/app/tenant-onboard/integrations/ | wc -l
4
$ grep -c "VERIFY" apps/admin/src/app/tenant-onboard/integrations/generic/page.tsx
8
$ grep -rni "stripe(\|@stripe\|googleapis\|oauth" apps/admin/src/app/tenant-onboard/integrations/ | wc -l
0
```

Note: AC4's literal `type="password"` count of 2 in stripe/page.tsx comprises the JSX attribute (line 69) and a doc-comment mention (line 41); the rendered password inputs (4x via MaskedSecret) are asserted by the spec's container query. AC9/AC10 cited from the reported QA run (jest 10/10 exit 0; tsc exit 0; eslint exit 0) — per the delegation the reviewer did not re-run the QA static suite.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-12 | frontend-lead | Code review (QA stage, seven criteria, A floor; grade and per-criterion findings below; HEAD 1fe9cf6c2; dev code 102f9caeb + b89e6361b) — grade A | Preconditions: (1) PASS — git status --short -- <slice + ticket + docs paths> is empty. (2) PASS — 102f9caeb, b89e6361b and 1fe9cf6c2 each carry `Refs: TKT-316b`; 102f9cae covers the four pages + pages.spec + session increment, b89e6361 covers package.json/bun.lock/stores/pages. (3) PASS-with-note — reviewer re-ran the AC greps verbatim, all reproduce (see ## Verification evidence); jest/tsc/eslint NOT re-run per delegation (reported QA: jest 10/10 exit 0, tsc exit 0, eslint exit 0). DISCREPANCY RECORDED: the delegation brief stated the frontend-QA Audit row was added 2026-11-12 — at review time the ## Audit table was EMPTY and no QA PASS section for 316b exists in docs/sessions/2026-11-12.md; the QA verdict is cited from the reported run, not from an in-tree record, and a committed QA row remains owed (devops-qa or QA lane). Per-criterion — A Quality: pages mirror the Slice-A/wizard-ui idiom ('use client' only at page boundaries, MaskedSecret helper, explicit stub-notice handlers; no silent failure paths); no leak in the masked-secret paths (fake bullet literals only; reveal toggle is an imperative DOM flip on a literal type=password JSX attribute; values never cross a prop boundary, never logged); the stores export reset() with zero call sites — part of the established fees.ts bounded-store idiom, recorded as a minor note, not blocking. B Pragmatic: diff confined to the four routes + spec + stores + manifest/lock; zustand 5.0.15 exact pin per the license row; the @serenity-kit/opaque bun.lock line syncs an already-declared manifest dependency (verified at b89e6361^) — not scope creep; no upstream backend wired, no real network, no new wire contracts, no schema/migration edits. C Secure: mask discipline holds (rendered password inputs all type=password; autoComplete=off x3 in stripe/page.tsx; generic page password input masked with autoComplete=off); zero fetch/storage/cookie in the slice (AC2 0, AC3 0), spec asserts this via part-joined literals; stub notices deliberate and name TKT-316b; ADR-008 honoured (Stripe-only, manual capture, no provider SDK — AC8 0); ADR-034 D1 bounded instance-scoped stores (die with the component instance; no token, no tenant field, no server response; D6 non-custody; reveal toggles deliberately stay DOM-imperative per the React 19 re-apply behaviour, disclosed in code comments). D Production-grade: dev/test mode exercised (jest green with the real bounded stores + jsdom; no infra; fail-closed against production — there is no fetch to mis-fire); prod mode IS the same client bundle under the tenant gate performing zero network calls by construction (AC2 = 0), and no prod integration backend exists to exercise (the frozen tenant-journey client exposes tenant/invitation/status endpoints only; inventing one is contract invention, owned by TKT-156b/c) — the venue browser boot is deliberately not performed and the reasoning is recorded here; masked-secret boundary holds identically in both modes; hardening (TLS/mTLS, KMS, retention) is infrastructure, not graded. E Testability: 10 deterministic specs; masked-input reveal flip asserted password to text to password; change states round-trip (store toggles + select onChange); no-fetch asserted (fetch global replaced, asserted never called); no Web Storage writes (Storage.prototype spies asserted) and empty cookie jar asserted; webhook URL string asserted; index not-connected x3; VERIFY markers; no provider SDK; AC4-AC8 re-reproduced verbatim by this reviewer (routes-ok / 0 / 0 / 2 / 3 / 1 / 1 / 4 / 8 / 0). F Goal & Scope: all four routes delivered with the field tables honoured (read-only mode display; masked account/publishable/secret/signing-secret; webhook display-only from opsBase() labelled display-only; manual-capture ADR-008 note; payout/settlement selects session-only; Add-to-Calendar toggles component-state; display-only sync selects; timezone display no-refetch; generic pattern examples with VERIFY markers and no provider selected; index static not-connected labeled stub); stub disclaimers because no backend exists; no scope creep, no contract drift; Out-of-scope held exactly. G Hygiene & currency: tsc exit 0 / eslint exit 0 (reported QA run; reviewer re-grep of the touched dirs shows no warning/error patterns); no deprecated APIs; zustand pinned exactly at 5.0.15; the one deliberate exception — @ts-nocheck in pages.spec.tsx — carries a recorded reason AND a named removal trigger (admin tsconfig exclude covering src/**/*.spec.tsx; TKT-316a decision log). Grade: A (floor A met). |
| 2026-11-12 | frontend-lead (closer) | Close-out: ACs re-executed and ticked (AC1-AC10); AC11 DEFERRED to devops-qa (see ## AC waivers); Status open to done; Agents (lifecycle) flipped; parent TKT-316 build-slice row B flipped open to done with SHAs in the row; README index row B flipped open to done in the same commit; session 2026-11-12.md appended | AC1 routes-ok PASS · AC2 0 PASS · AC3 0 PASS · AC4 2/3 PASS (reproduced verbatim) · AC5 1/1 PASS · AC6 4 PASS · AC7 8 PASS · AC8 0 PASS · AC9 exit 0 (reported QA run, not re-executed per delegation) · AC10 exit 0 (reported QA run, not re-executed per delegation) · AC11 DEFERRED to devops-qa — the doc-integrity gate runs as the final gate AFTER this close and is not ticked here. Commit evidence (all carry Refs: TKT-316b): 102f9caeb (feat slice B — four pages + 10 specs), b89e6361b (zustand splice — stores consolidated under lib/stores per user ruling 2026-11-12, ADR-034 D1), 1fe9cf6c2 (session record); close-out commit: this commit. 10/11 ACs ticked; AC11 and the uncommitted QA Audit row owed by devops-qa / the QA lane. Refs: TKT-316b |

## Risks / open questions

- Record gap: the frontend-QA verdict (PASS, 2026-11-12) was reported by the dispatching Supervisor but never committed to this ticket's ## Audit section or docs/sessions/2026-11-12.md — the QA lane or devops-qa owes a committed row; the closer recorded the discrepancy rather than fabricating it.
- Stakeholder may expect connect buttons to work; the stub notice names this ticket so the expectation is traceable to the backend ticket that owns wiring.
- If ops later ships an integrations endpoint, the stub handlers are the single seam to replace — no other page depends on them.

## Files touched (TKT-316b)

- `docs/tickets/TKT-316b-tenant-admin-integrations-build.md` — this ticket (created, docs-only cut; no `apps/` paths in this commit).
- `apps/admin/src/app/tenant-onboard/integrations/page.tsx`, `- stripe/page.tsx`, `- calendar/page.tsx`, `- generic/page.tsx`, `- pages.spec.tsx` — slice B implementation (102f9caeb, Refs: TKT-316b).
- `apps/admin/src/lib/stores/integrations-calendar.ts`, `- integrations-stripe.ts`, `apps/admin/src/app/tenant-onboard/integrations/{calendar,stripe}/page.tsx`, `apps/admin/package.json`, `bun.lock` — zustand 5.0.15 adoption + store consolidation under lib/stores per user ruling 2026-11-12, ADR-034 D1 (b89e6361b, Refs: TKT-316b).
- `docs/tickets/TKT-316b-tenant-admin-integrations-build.md` — closer flip to done (this commit): AC1-AC10 ticked, AC11 DEFERRED with ## AC waivers row, Audit re-review + closer rows.
