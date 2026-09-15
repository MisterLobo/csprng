# Ticket: Auth flow browser tests (login + register)

- **Type:** feature
- **Tags:** frontend, testing, security
- **Status:** open
- **Responsible agent:** frontend-testing
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Related tickets:** TKT-101 (customer login live proof; AC 3 test-pinned), TKT-045 (auth login pages), TKT-100 (email sub login)

## Goal

Playwright e2e specs cover `/auth/login` and `/auth/register` end-to-end: form rendering, submission path, navigation, and no-enumeration contract verification (no sensitive data leaks in DOM/response). Provides the test-pinned live-proof mechanism for TKT-101 AC 3.

## Background / context

TKT-101 remains `in-progress` (only AC 1 met; ACs 2-6 pending user/operator action). AC 3 requires "test-pinned" live confirmation of regular-user login. Playwright tests in `apps/web-e2e/` (playwright.config.mts present, only `example.spec.ts` exists) are the appropriate vehicle. Scope is the two pages (`login/page.tsx`, `register/page.tsx`) — not the full auth surface (SSO, invite-accept, reset) per clarification.

## Scope

- In scope:
  - `apps/web-e2e/src/auth/login.spec.ts`: visit `/auth/login`, verify form elements, submit flow, navigation, response contracts (no raw sub/email exposure, frozen vocabulary preserved).
  - `apps/web-e2e/src/auth/register.spec.ts`: visit `/auth/register`, verify form, submit, navigation.
  - Both specs run via `pnpm nx run web-e2e:e2e` (or underlying `playwright test`).
  - Preserve no-enumeration: assertions confirm error messages are generic (not sub-specific) and no record-key leakage in DOM/network.
- Out of scope / non-goals:
  - SSO login (`/auth/sso-login`), provider invite accept (`/auth/provider-invite-accept`), password reset (`/auth/reset-password`, `/auth/forgot-password`), B1 admin grant CLI (`TKT-082`).
  - Real SMTP/vendor email verification (noop sender only, `TKT-099`).
  - Actual live DB mutation (tests must be hermetic / mock-boundary where possible; no production data mutation).

## Plan

1. Read existing `playwright.config.mts`, `example.spec.ts`, `login/page.tsx`, `register/page.tsx` to understand form fields, navigation, and vocabulary.
2. Write `auth/login.spec.ts` and `auth/register.spec.ts` with Playwright `test`/`expect`.
3. Verify specs run: `pnpm nx run web-e2e:e2e -- --project=auth` or direct `npx playwright test src/auth/`.
4. Confirm tests pass; record commit SHA.

## Decision log (reasoning required)

| Date       | Decision                                                        | Reasoning                                                                                                                                                                                                                       | Alternatives rejected (and why)                                                                                                                   |
| ---------- | --------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-15 | New TKT-107 separate from TKT-101; scope login + register only  | User clarified "login/register" after QA session. Separate ticket preserves one-defect-per-ticket; TKT-101 stays focused on the orphan-record diagnosis/fix-vehicle.                                                            | Folding into TKT-101 (rejected: TKT-101's AC 3 is the live-proof outcome; this is the test-vehicle feature, not the bugfix; separate close gates) |
| 2026-09-15 | Scope Playwright e2e (`apps/web-e2e/`) not component/unit tests | Workspace has `playwright.config.mts` + `example.spec.ts` — the established e2e runtime (`frontend-testing` agent owns `web-e2e`). Component-level tests would miss the full HTTP→gateway→core path that TKT-101 AC 3 requires. | Component tests only (rejected: misses full auth boundary; no live-proof value for TKT-101 AC 3)                                                  |

## Acceptance criteria

- [ ] `login.spec.ts` exists and passes (`npx playwright test src/auth/login.spec.ts` green).
- [ ] `register.spec.ts` exists and passes (`npx playwright test src/auth/register.spec.ts` green).
- [ ] No-enumeration contract verified in tests: error messages generic, no sub/email leakage in response/network.
- [ ] Tests commit atomically (`feat(web-e2e): ...`) with `Refs: TKT-107`; no push.
- [ ] TKT-101 session/index updated with test reference (does NOT close TKT-101 — AC 2/4/5/6 still need user/operator action).

## Verification

- Command evidence from `pnpm nx run web-e2e:e2e` or `npx playwright test src/auth/` (output captured in session/file).

## Risks / open questions

- Playwright tests against live dev cluster (`localhost` or Tilt-served) — ensure `CSPRNG_ENV=dev`, no mutation of production records. Tests should fail-safe (no destructive asserts).
- If `register` path requires `CSPRNG_DEFAULT_APP_SLUG` / entry-channel context (`TKT-104` wiring), test fixtures must include that metadata or mock it.
