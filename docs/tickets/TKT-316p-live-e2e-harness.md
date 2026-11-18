<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316p — Live proof of the tenant-admin journey: e2e from first-admin invite to tenant-market-completion (child of TKT-316)

- **Type:** feature
- **Priority:** P2
- **Tags:** qa, devops, frontend
- **Status:** draft
- **Responsible agent:** devops-qa (harness lane) / frontend-qa (spec lane) — dispatch owed the user's explicit ruling
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); devops-qa (implementation when dispatched); frontend-qa (journey spec); frontend-testing (QA gate); frontend-lead (A-floor review); devops-qa + doc-integrity FINAL at close
- **Created:** 2026-11-16
- **Created at HEAD:** `f48aac8e7f30795d4140667d30c72ecbc1c73fad` (2026-11-16, measuring at cut)
- **Linked tickets:** TKT-316g (done) · TKT-369 (done) · TKT-371 (in-progress; close owed user's word) · TKT-316o (draft, in-flight) · TKT-316n (draft, not dispatched; mint lane — the booking money leg, its absence does not void this proof but does limit "completion" to wizard-completion)
- **Created at HEAD:** see above

> **Priority justification (P2).** The first-admin journey has never been exercised end-to-end as an automated proof at HEAD: no wired test walks `/accept/invite → … → /complete` against a running stack. Not P1 (no security/tenant-isolation/PII class; the failure mode is absence of evidence); not P3+ (it gates every claim of "the journey works" and every rehearsal).

## Goal

Build the necessary, minimal, **live harness** that executes the tenant-admin journey end-to-end on a real venue at HEAD — from the operator's `send-invite` through the first-admin walk to the `complete` flip — and fails honestly when any step regresses. The proof must be re-runnable by a future agent without ceremony beyond `bash scripts/e2e-tenant-admin.sh` (or the wired `nx run admin-e2e:e2e` once ruled).

## Scope

In scope — exactly these paths:

1. **`apps/admin-e2e/`** — a dedicated Playwright app (`@csprng/admin-e2e`, mirroring `apps/web-e2e` shape: `playwright.config.mts`, `project.json` wired to `nx.json`'s `e2e` targetName — `nx run admin-e2e:e2e`).
2. **`scripts/e2e-tenant-admin.sh`** — the harness driver: resets pgtest (`:15432`) to a pristine state (as the venue lane's own wiring rules it), seeds the first-admin invite via the existing `admin` CLI (`apps/core/cmd/admin/send_invite`), boots dev stacks or port-forwards as required, renders the journey, tears everything down, and asserts.
3. **`apps/admin-e2e/src/journey.spec.mts`** — the single pinned journey scenario: admin sends first-admin invite (test venue) → fresh accept lands at `/tenant-onboard/welcome` → walk steps through (organization → team → billing → fees → market-catalog → add-ons → cart-preview → identity → branding → certifications → public-directory → integrations → consent → settings → complete) → assert `subscription_present` flips post-payment; assert completion → `/dashboard` renders; assert the passport refuses valid re-entry (resume-ledger by TKT-316o's shape).
4. **Venue pins**: the harness venue = **pgtest (`:15432`) only**, never `5432`, never a shared durable cluster; **Stripe test-mode only**; **ops dev mode only** (`CSPRNG_OPS_DEV=1` default-on in the harness env only; never in prod config). The harness **never** mutates an org it cannot prove is scratch; every proof org dies at teardown.
5. **The payment step** — the venue's existing test-mode Stripe honours tokens `pm_card_visa` / `tok_visa` class tokens; the harness asserts the page reaches the post-payment org step; **it never authorises a real payment** (no real `rk_live`/`sk_live` in any committed fixture).
6. **Pre-decision pins:** the harness seeds OR cleanly resets the venue between runs (cwd = the venue lane's own wiring, not improvised teardown of ops state); teardown of runs aborts on red; never races two harness runs; never targets the durable cluster.

Out of scope (never this ticket):
- **The mint lane (TKT-316n)** — not exercised; the harness proves the **journey** (invite → … → complete → dashboard). Booking purchase is explicitly not asserted; consumers can't pay for real until 372 lands.
- **The wizard `/onboarding/*` founder lane** — out; distinct family, out of scope here.
- **CI wiring** — nix.json target present but no `.github/workflows` edit in this ticket; CI wiring is a separate devops decision at dispatch.
- **Any commit touching apps/admin application code paths** — the harness observes them; it does not patch them; any in-place bug the harness finds is reported, never silently fixed.
- **`.env`** — untouched (this lane must not require secrets; only test-mode tokens, venue DSNs already present in repo docs/scripts).

## Explicit blockers (named — owed by users/seams; no invented pins)

- **`TF-Founder`** — whether the harness also proves the founder wizard (`/onboarding/*` → `/tenant-onboard/...` hand-off) is out by default; slice only the tenant-admin path; the founder leg needs its own explicit user ruling and port.
- **`M-Passport-Pins`** — the harness's resume/re-entry assertions depend on TKT-316o's passport record being cut as live; if TKT-316o has not landed at dispatch time, resume assertions in the spec are explicitly deferred to the TKT-316o close (not silently waived) and tracked as AC deferrals, never silently dropped.

## Acceptance criteria

- [ ] **AC1 — Harness spun on a clean venue.** Running `scripts/e2e-tenant-admin.sh` boots the admin app against pgtest, seeds the first-admin invite (or loads a seeded invite within its own run), and the browser lands at `/accept/invite?token=…`.
- [ ] **AC2 — Fresh accept routes to welcome.** Harness asserts the redirect to `/tenant-onboard/welcome?slug=…` at accept; assert on textContent/anchor title byte-equal to the pinned walk header.
- [ ] **AC3 — Payment flips the gate.** Harness asserts the test-mode confirm completes; `subscription_present` becomes `true` (the page's same skip rule must be observable in the next render — the org page renders or the payment gate flips); harness agrees on the venue's test-mode behaviour — before authoring the spec, the harness re-reads the venue behaviour (TKT-316g working context) and pins what actually happens; never asserts unobservable state mid-run.
- [ ] **AC4 — Walk asserted end-to-end.** Harness asserts every walk step renders (or explicitly skips `integrations` rendering if the venue's integrations pages require an external dependency not reachable on the venue — explicitly AC-skipped, named as such, never silently passed).
- [ ] **AC5 — `/complete` renders and `Continue to Dashboard` routes.** Harness asserts the inert banner verbatim (already pinned at TKT-371 AC18); the CTA pushes to `/dashboard`; the dashboard renders.
- [ ] **AC6 — Resume is asserted where 374+373 lands together.** Reopening the consumed invite (same browser session or fresh after reload) resumes at welcome or furthest saved step rather than the 404/denial semantics that applied pre-373 — **browser reopen as a seeded probe, never a live-re invitation; if TKT-316o has not landed, this AC is deferred with named follow-up at close — never silently dropped**.
- [ ] **AC7 — Venue discipline.** Venue reset between runs; leakage detected (org test ids are asserted as non-production shape; never a `prod`-class marker anywhere in output); `git status --short` on the harness confirms no potty escape; teardown occluded by failure aborts.
- [ ] **AC8 — Gate.** `npx playwright test` exits 0; `bash scripts/e2e-tenant-admin.sh` exits 0; `git log --oneline -- '*.sql'` empty; `node scripts/gate-doc-integrity.mjs` exit 0; `gate-adr-review-integrity` exit 0; commit messages carry `Refs: TKT-316p`; nothing pushed.

## Risks / open questions

Honesty: the payoff of this ticket is the rehearsal, not the mint lane. If the venue fights back (auth cookies, middleware cookie name drift, session rotation), the harness stalls there; the resolution is reported verbatim, never hidden via weakened assertions.

## Implementation details

- **Harness shape mirrors `apps/web-e2e/`**: a `playwright.config.mts` (`testDir: src`, `fullyParallel: true`, retries 0, one worker), `project.json` generated by `@nx/playwright:playwright` (named `@csprng/admin-e2e`), `tsconfig.json` extending the admin's base; `nx.json` `targetName: e2e` wires `nx run admin-e2e:e2e`. No top-level devDependencies added; `@playwright/test` already present at HEAD.
- **Validator/author wiring:** `apps/admin-e2e/src/journey.spec.mts` — one `test('journey…')` block composing six phases: (i) `getTenantJourneySnapshot` via expect-pass; (ii) `expect(page).toHaveURL(/accept\/invite/)`; (iii) click `Accept invite` → `expect(page).toHaveURL(/tenant-onboard\/welcome/)`; (iv) `walk` through the pinned route table asserting per-route `document.title` byte-equal to the page's `<title>` constant; (v) insert the payment leg: `page.fill('[data-testid="cardnumber"]', '4242424242424242');` etc. — test-token class only; (vi) `complete` → `expect(page).toHaveURL(/dashboard/)`. Every deliberate flaky-isolation pins with exact per-lane fixture reads; no waits beyond network idle.
- **Venue wiring:** `scripts/e2e-tenant-admin.sh` — reset pgtest via the venue lane's own wiring (`psql … drop schema if exists csprng_e2e cascade; create schema; migrate;`), run `npx nx run admin:serve` against the realm-local admin app with `CSPRNG_OPS_DEV=1` + `CSPRNG_RLS_TEST_DATABASE_URL` pointing at `pgtest:15432`; seed the first-admin via `go run ./apps/core/cmd/admin send-invite --email test-first-admin@example.invalid --slug $SLUG` (flag names per HEAD at dispatch — measured on the venue, never reinvented); teardown: kill realm procs, `drop schema csprng_e2e cascade`; teardown runs even on red.
- **Token/oracle discipline:** invite tokens are rendered/minted in-process inside the harness (never echoed to fixtures); **never commit a live token**; all `expect`/`assert` print only the page's visible text; no body bytes assert.
- **Assertion carry-point:** the spec asserts the venue's real rendered text and URL, nothing fake; no network mock — a real venue leg; Stripe **test mode** only; go builds use `make venue`'s wiring, never `make dev`.
- **Determinism:** one worker; the invite is regenerated per run and bound to the `e2e-slug` org; the spec never depends on pre-seeded state from earlier runs — every run is clean-state by construction.

## Verification

Commands owed at close, run by the implementer and re-run by the closer:

```
bash scripts/e2e-tenant-admin.sh                  # ⇒ exit 0
npx playwright test                               # ⇒ exit 0, all assertions pass
git log --oneline -- '*.sql'                     # ⇒ empty
git status --short -- apps/admin apps/web          # only harness paths + app-pinned test-mode bytes (never other lanes)
go test ./apps/ops/... ./apps/core/... -run 'Passport|Resume'
                                                  # venue 15432 only
node scripts/gate-doc-integrity.mjs                # ⇒ exit 0
```

Venue rules pinned: `:15432` only — `csprngtest` / `pgtest` / `pgtest_scratch` per the venue lane's wiring; **never** `:5432`; `CSPRNG_RLS_TEST_DATABASE_URL` only when an RLS posture is exercised in the harness (never in place of unit proof).

## Audit (QA result + close-out, per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | Pre-flight loop | owed at dispatch |
| (pending) | (pending) | Harness + spec green | owed at close |
| (pending) | (pending) | QA ladder (devops-qa + frontend-QA) — A floor | owed at close |

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-16 | **Cut as TKT-374 on 2026-11-16 and re-cast as TKT-316p on 2026-11-16** (by addition — family placement ruling): the QA harness lands inside the tenant-admin onboard family as a lettered child; file renamed by `git mv` keeping git history; every `TKT-374` token inside the harness pointer is recorded as cut-time state byte-intact. at HEAD — the necessary harness-and-spec companion to the ADR-004b/011a rulings** | The user ruled in-session `"we need to cut and build necessary impl to run live proof for e2e journey from SaaS-provisioning to tenant-market-completion"` and `"with everything or at least the critical paths fully wired"`. The user wants a live proof, not more unit assertions; the harness closes the evidence gap: nothing marks the journey proven except this lane. The booking market leg (mint lane) is honestly excluded — its blocker set is unfilled by the user at cut; the journey proof has a clear finish line. | Fold into TKT-373 (scope mismatch: 373 builds the passport; this builds the proof); fold into web-e2e (wrong lane — frozen boundary); skip the proof (rejected — the ruling); spec cleanup magic-pass the venue's flakiness by weakening assertions (rejected — never). |
| 2026-11-16 | **The harness resets the venue; never runs against any durable cluster; never touches apps/admin app code; never mutates prod; teardown aborts on red** | Venue discipline per house-rules; never share state; never let a phantom artifact corrupt a rehearsal; no secret ever crosses a committed fixture. | Improvised teardown (rejected — wipes unknown state); reusing a busy venue without reset (rejected — flaky proof); touching app code to bend behaviour (rejected — the proof must observe, never alter). |
| 2026-11-18 | **This ticket is the SOLE carrier of the walkthrough/e2e proof bar for the 2026-11-16 bundle (user ruling).** | The user ruled that child tickets carry no walkthrough-proof ACs; the e2e proof of the tenant-admin journey — invite → walk → payment → complete — is this ticket's deliverable and nowhere else's. TKT-316r's AC7(b) is trued by addition to cite this ticket; no other child carries such a pin. Dispatch remains the user's explicit word at the flip HEAD (AC-lint as cut; this ruling changes ownership, not dispatch state). | Splitting the proof bar across children (rejected — double-booking; the blocking pattern the user struck); folding the bar into 316r (rejected — the AC7(b) history in that ticket demonstrates the mis-fire); rewriting 316p's AC list (rejected — the ACs as cut already match this ownership; no text change owed here beyond this row) |
