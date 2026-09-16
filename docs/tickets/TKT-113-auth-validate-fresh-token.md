# Ticket: Gateway `POST /api/v1/auth/validate` 401 `invalid_or_expired` for freshly-issued login tokens (dev)

- **Type:** bugfix
- **Tags:** backend, security, testing
- **Status:** open
- **Responsible agent:** backend-auth
- **Created:** 2026-09-16
- **Linked sessions:** `docs/sessions/2026-09-16.md`
- **Related tickets:** TKT-112 (login redirect/dashboard guard — frontend done, this residual), TKT-101 (customer login GetRecord not-found — tenant-gate, in-progress), TKT-110 (handshake crypto, done)

## Goal

A freshly-issued dev login token passes gateway `POST /api/v1/auth/validate` (200) so the `/dashboard` proxy guard lands instead of bouncing to `/auth/login?reason=unauthorized`.

## Background / context

Residual of TKT-112, whose cookie layer is proven fixed. TKT-112 Verification (2026-09-16, frontend-dev + supervisor rerun): live throwaway register→login plants the session cookie (`POST /api/auth/session` → `Set-Cookie: csprng_auth_token=…; Path=/; HttpOnly; SameSite=lax`, 532-char `httpOnly:true` cookie present), `router.replace('/dashboard')` fires, and the `?redirect=` loop is gone — yet landing still fails at the guard because gateway `POST /api/v1/auth/validate` returns **401 `invalid_or_expired`** for the fresh token, reproduced via direct fetch on the exact planted token. `NEXT_PUBLIC_GATEWAY_URL=http://localhost:3001` so the proxy reaches the gateway — the failure is gateway→core `ExchangeAssertion`, not connectivity. Overlap check against TKT-101 (this ticket's Decision log): TKT-101 owns the pre-password `GetRecord` tenant-gate miss for orphan rows (record exists, nil-tenant, zero memberships — login never mints a token); here the handshake succeeds and a token IS minted, then validate rejects it — a distinct post-mint wiring gap (token minted at login vs what validate/Core expects), affecting fresh users, not orphans.

## Scope

- In scope:
  - Validate path: gateway `auth.service.ts:113-122` (`UNAUTHENTICATED` → `invalid_or_expired` envelope) → signal/core `ExchangeAssertion` in dev.
  - Token-shape agreement login-vs-validate: what login mints (format, issuer/audience, TTL/clock-skew, key/env) vs what validate/Core expects in dev.
  - Reproduce with a throwaway dev user; fix at the agreeing layer; login→dashboard green + regression.
- Out of scope / non-goals:
  - Cookie/page/proxy layers (TKT-112 done — cookie plants, `replace()` fires).
  - Handshake crypto / `finishLogin` byte handling (TKT-110 done).
  - Production data mutation.

## Plan

1. backend-auth: reproduce with a throwaway dev user — register→login→capture fresh token→`POST /api/v1/auth/validate`, pin the 401 and trace gateway→signal→core (`ExchangeAssertion`) with request IDs/logs to identify the exact mismatch (token shape, key/env, TTL/skew, issuer/audience).
2. Fix at the agreeing layer (mint side or validate side — whichever the evidence implicates); keep no-enumeration + frozen-vocabulary envelopes intact.
3. Verify: fresh-token validate 200, login→dashboard landing e2e green, regression pinned; backend-testing/backend-qa gates on touched packages.
4. Owner commit atomically (`fix(auth): ...`, `Refs: TKT-113`); no push.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                    | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Alternatives rejected (and why)                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| ---------- | ----------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-16 | (project-manager) New TKT-113 separate from TKT-101/TKT-112; number 113 = max 112 + 1; owner `backend-auth` | One defect per ticket: TKT-101 owns the pre-password `GetRecord` tenant-gate miss (orphan nil-tenant rows — login never mints, `records.go:272` denies before any password check); TKT-112 owns the post-success redirect/cookie/proxy layers (frontend done, cookie plants, `replace()` fires). This symptom is a distinct third boundary — post-mint validate rejects a freshly-minted token (`401 invalid_or_expired` on the exact planted token via direct fetch, gateway reachable at `localhost:3001`). Fresh throwaway users reproduce it, so it is not the TKT-101 orphan population. 113 is next free (numeric max 112; `106a–106i` are suffixed variants, not numeric max). Owner `backend-auth` because session/token validity across gateway→core is its scope. | Reusing TKT-101 (rejected: pre-mint record lookup vs post-mint validate — different boundary, different population: orphans fail before mint, fresh users mint then fail validate) / reopening TKT-112 under frontend (rejected: TKT-112 cookie layer proven fixed with evidence; residual is gateway→core `ExchangeAssertion`, backend-owned) / owner `frontend-lead` or `devops-lead` (rejected: not a page/guard or infra issue — proxy reaches gateway; token agreement is backend-auth) |
| 2026-09-16 | (project-manager) Type `bugfix`, tags `backend, security, testing`                                          | Broken product behavior (fresh login cannot land on dashboard), so `bugfix` per template taxonomy. Work centers on the gateway→core validate path (`backend`), with a token-validity/no-enumeration dimension (`security`) and a landing-e2e/regression dimension (`testing`); tags mirror that split within max-3, most-specific first.                                                                                                                                                                                                                                                                                                                                                                                                                                    | `feature` (rejected: no new capability — restoring expected validate-then-land) / fewer tags (rejected: all three dimensions carry ACs — validate fix, no-enumeration intact, e2e regression)                                                                                                                                                                                                                                                                                                |

## Acceptance criteria

- [ ] Fresh-token validate 200: a throwaway dev user's freshly-issued login token passes `POST /api/v1/auth/validate`.
- [ ] Dashboard landing e2e: login→`/dashboard` lands (no `?reason=unauthorized` bounce); regression pinned.
- [ ] No-enumeration intact (generic `invalid_or_expired` envelope only; no sub/token leakage).
- [ ] `go test` green + `go vet` clean on touched packages (if backend code changed); gateway suite green if touched.
- [ ] No new dependencies.

## Verification

<Commands run and their evidence — owed by the implementer. TKT-112 carryover evidence: `POST /api/auth/session` plants `httpOnly:true` cookie; `replace('/dashboard')` fires; direct-fetch `POST /api/v1/auth/validate` on the planted token → 401 `invalid_or_expired`.>

## Risks / open questions

- Whether the mismatch is token shape (format/claims), key/env disagreement (dev signing vs validating key), or TTL/clock-skew — step 1 must decide with gateway→core trace evidence, not assumptions.
- Dev-only vs shared-path defect: if the agreeing-layer fix touches shared mint/validate code, prod/parity impact must be assessed before landing.
- TKT-101 orphan rows remain a separate population with a separate product decision — no fix here may alter the tenant gate to paper over validate.
