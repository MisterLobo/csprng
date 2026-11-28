<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-416c — Boolean-only `remember`, separate refresh cookie and BFF refresh consumer (lettered child of TKT-416)

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend, security
- **Status:** draft
- **Responsible agent:** frontend-lead (implementer accountable once dispatched; pre-flight first)
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-qa (testing, pending); frontend-lead (QA + closer, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md` (cut); `docs/sessions/2026-11-28.md` (ADR acceptance and specialist rulings)
- **Depends on:** [TKT-416 parent](TKT-416-remembered-session-continuity-implementation.md) (`draft`, coordination only); [ADR-017b](../adr/ADR-017b-remembered-session-continuity.md) `accepted`. No dependency on 416a/416b for START; the Core refresh result is consumed over the existing Gateway-only path.

## Goal

The web BFF accepts only a boolean `remember`, plants a distinct server-issued HttpOnly `csprng_refresh_token` cookie with the ruled attributes and never a client-chosen lifetime, resolves tenancy server-side, and exposes a POST-only same-origin `POST /api/auth/refresh` consumer that neither refreshes nor rotates on a cross-site request.

## Requirements

- **R1 — Boolean-only `remember`.** Any non-boolean `remember` value and any client numeric lifetime field is rejected; absent, unchecked or unknown values yield session-only cookies. Supersedes: none.
- **R2 — Separate refresh cookie.** `csprng_refresh_token` carries only the refresh credential with `HttpOnly`, `Path=/api/auth` (never `/`), `SameSite=Lax`, `Secure` on HTTPS using the existing detection, and host-only with no `Domain`. Supersedes: none.
- **R3 — Server-side tenancy.** No refresh cookie is planted when tenancy is absent or client-supplied; no cookie is readable across tenant channels. Supersedes: none.
- **R4 — No JS-readable credential.** Neither cookie is written by `document.cookie`, read by JS, or placed in `localStorage`, `sessionStorage` or any JS module variable. Supersedes: none.
- **R5 — POST-only same-origin refresh.** `POST /api/auth/refresh` rejects every non-POST method and guards on `Origin`/`Referer`; a cross-site POST neither refreshes nor rotates; no CSRF token is introduced. Supersedes: none.
- **R6 — Expiry discriminator and generic errors.** An access-token-expiry 401 carries `code: 'access_token_expired'` for [TKT-416d](TKT-416d-single-flight-refresh-and-signout.md); all other errors stay generic with no account or token enumeration. Supersedes: none.
- **R7 — TTL boundary.** No numeric lifetime is pinned or accepted from the client; production remembered configuration is blocked pending the ratified ADR-017 sibling. Supersedes: none.
- **R8 — Composed evidence.** This child owns exactly one token, `COMPOSED_416C_OK`, pasted into its `## Verification` at close. Supersedes: none.

## Background / context

[ADR-017b D1/D3](../adr/ADR-017b-remembered-session-continuity.md#decision) rule that "Remember me" selects only the refresh leg, and that the refresh credential lives in a separate server-issued HttpOnly cookie. Today the BFF route plants `csprng_auth_token` with a **client-supplied** `maxAge` clamped to [60s, 24h] ([session/route.ts:13-51](../../apps/web/src/app/api/auth/session/route.ts#L13-L51)), and the clamp is explicitly not a security boundary. The frontend-lead review of that ADR named `POST /api/auth/refresh` with POST-only plus an `Origin`/`Referer` same-origin guard as the consumer; a double-submit CSRF token is rejected because it would need a JS-readable credential.

## Scope

- In scope:
  - `apps/web/src/app/api/auth/session/route.ts` (plant and clear both cookies), a new `apps/web/src/app/api/auth/refresh/route.ts`, and their colocated specs `route.spec.ts`.
  - The `remember` validation, tenancy refusal, cookie attributes, cross-site guard and the expiry discriminator.
- Out of scope / non-goals:
  - Core claim profile and rotation — [TKT-416a](TKT-416a-sid-claim-and-refresh-rotation.md).
  - Store, schema and NATS bridge — [TKT-416b](TKT-416b-auth-sessions-and-subject-bridge.md).
  - Client trigger, single-flight, sign-out copy and step-up/limiter negatives — [TKT-416d](TKT-416d-single-flight-refresh-and-signout.md).
  - Any lifetime number, any ADR edit, any deployment manifest.
- Boundary with consumed interfaces: this child calls the existing Gateway-only auth client; it does not implement Core rotation and never holds a Core credential server-side beyond the proxied exchange. The refresh cookie is consumed by 416d only through the HTTP endpoint — the client never reads it.

## Implementation details

- In `POST /api/auth/session`, parse `remember` with an exact boolean check: `typeof remember === 'boolean'`. Reject a string such as `'yes'`, a number, or any lifetime field such as `maxAge`/`ttl`/`expiresIn` with a generic 400 and no reflect of the submitted value. Absent or invalid values mean session-only cookies (no `Max-Age` on the refresh cookie).
- Plant `csprng_refresh_token` with `httpOnly: true`, `path: '/api/auth'`, `sameSite: 'lax'`, `secure` derived from the existing HTTPS detection, and no `domain` key. The access cookie keeps its current name and `Path=/` but loses the client-supplied `maxAge`.
- Resolve tenancy from the server-side session context only. When tenancy is absent or the request supplies its own tenant value, return a generic refusal and plant no cookie at all; the cookie's host-only scope plus the tenant channel is the isolation boundary.
- `POST /api/auth/refresh` accepts POST only and returns 405 for every other method. It compares `Origin` (falling back to `Referer`) against the request host using the existing server-side origin helper; a mismatch returns a generic 401/403 and performs zero rotation. No CSRF token field is added anywhere.
- On an access-token-expiry 401 the BFF response body carries `code: 'access_token_expired'`; this is the sole trigger contract consumed by 416d. Every other failure returns the existing generic error shape with no account, token or tenant enumeration.
- Spec case labels are pinned: `cookie_http_only`, `cookie_path_api_auth`, `cookie_samesite_lax`, `cookie_secure_https`, `cookie_no_domain`, `cookie_host_only_per_tenant`, `no_js_storage`, `remember_non_boolean_rejected`, `client_lifetime_rejected`, `remember_absent_session_only`, `tenancy_absent_no_cookie`, `tenancy_client_supplied_no_cookie`, `cross_tenant_cookie_unreadable`, `refresh_post_only`, `refresh_same_origin_guard`, `cross_site_no_rotation`, `expiry_401_code`.

## Plan

1. Change the session route's `remember` validation and cookie planting, with the pinned spec labels.
2. Add the POST-only same-origin refresh route and the expiry discriminator.
3. Run the scoped jest suite, `tsc` and `eslint`; paste evidence into `## Verification`.
4. QA gate (owner: testing + QA agents + team lead): run the scoped suite with coverage, run static analysis (`npx tsc --noEmit`, `npx eslint <paths>`), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit. Append `COMPOSED_416C_OK` to `tmp/tkt-416c/composed-evidence.txt` and to `## Verification`.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Reject non-boolean `remember` and client lifetime fields outright rather than coerce or clamp. | A clamp bounds a client-supplied number but does not make the flag a security boundary; the ADR's fail-closed carrier requires refusal. | **Coerce `'yes'` to true** (rejected: D1 requires exactly a boolean). **Keep the `maxAge` clamp** (rejected: D6 forbids client-supplied lifetime as a boundary). |
| 2026-11-29 | Use `Path=/api/auth` for the refresh cookie and never `Domain`. | Host-only plus the tenant channel preserves ADR-025 per-tenant isolation; the existing route already records that cross-subdomain sharing needs an ADR. | **`Path=/`** (rejected: sends the refresh credential to every route). **Cross-subdomain `Domain`** (rejected: breaks tenant isolation and needs an ADR). |
| 2026-11-29 | Guard the refresh route with `Origin`/`Referer` and no CSRF token. | A double-submit token would need a JS-readable credential, reintroducing the surface the HttpOnly cookie exists to remove. | **CSRF token cookie** (rejected: JS-readable surface). **No guard** (rejected: D8 cross-site negative). |
| 2026-11-29 | Emit `code: 'access_token_expired'` for the D9 trigger. | The client cannot read the HttpOnly cookie's expiry and the rehydration route returns no expiry field; a byte-stable discriminator is the only way to refresh on expiry without refreshing on every 401. | **Any 401** (rejected: D9 forbids refresh on authz and validation failures). **Client timer** (rejected: D9 and no readable `exp`). |
| 2026-11-29 | Pin no numeric TTL. | Both owners BLOCKED the ADR-017 §3/§7 values; session-only fallback needs no number and the remembered configuration is gated on the lettered sibling. | **15min/24h from `caching.md:23`** (rejected: non-binding and contradicted by code). |

## Acceptance criteria

- [ ] **AC1 — Cookie attributes are exactly the ruled set. (R2)** Pass bar: `bash -c 'cd apps/web && npx jest --config jest.config.cts src/app/api/auth/session/route.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && for c in cookie_http_only cookie_path_api_auth cookie_samesite_lax cookie_secure_https cookie_no_domain; do grep -Fq "$c" src/app/api/auth/session/route.spec.ts || exit 1; done && echo COOKIE_ATTRS_OK'` → exit 0, stdout `COOKIE_ATTRS_OK`.
- [ ] **AC2 — Refresh cookie path is `/api/auth`, never `/`, and has no `Domain`. (R2)** Pass bar: `bash -c 'grep -Fq "csprng_refresh_token" apps/web/src/app/api/auth/session/route.ts && grep -Fq "path: '\''/api/auth'\''" apps/web/src/app/api/auth/session/route.ts && ! grep -qi "domain:" apps/web/src/app/api/auth/session/route.ts && echo REFRESH_COOKIE_OK'` → exit 0, stdout `REFRESH_COOKIE_OK`.
- [ ] **AC3 — Non-boolean `remember` and client numeric lifetimes are rejected. (R1)** Pass bar: `bash -c 'cd apps/web && npx jest --config jest.config.cts src/app/api/auth/session/route.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && for c in remember_non_boolean_rejected client_lifetime_rejected remember_absent_session_only; do grep -Fq "$c" src/app/api/auth/session/route.spec.ts || exit 1; done && echo BOOLEAN_CONTRACT_OK'` → exit 0, stdout `BOOLEAN_CONTRACT_OK`.
- [ ] **AC4 — Tenancy negatives: no cookie when tenancy is absent or client-supplied, none readable across tenants. (R3)** Pass bar: `bash -c 'cd apps/web && npx jest --config jest.config.cts src/app/api/auth/session/route.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && for c in tenancy_absent_no_cookie tenancy_client_supplied_no_cookie cross_tenant_cookie_unreadable; do grep -Fq "$c" src/app/api/auth/session/route.spec.ts || exit 1; done && echo TENANCY_NEGATIVES_OK'` → exit 0, stdout `TENANCY_NEGATIVES_OK`.
- [ ] **AC5 — No JS-readable token storage. (R4)** Pass bar: `bash -c '! grep -rniE "document\.cookie|localStorage|sessionStorage" apps/web/src/app/api/auth/ && grep -Fq "no_js_storage" apps/web/src/app/api/auth/session/route.spec.ts && echo NO_JS_STORAGE'` → exit 0, stdout `NO_JS_STORAGE`.
- [ ] **AC6 — Refresh route is POST-only with a same-origin guard. (R5)** Pass bar: `bash -c 'test -f apps/web/src/app/api/auth/refresh/route.ts && cd apps/web && npx jest --config jest.config.cts src/app/api/auth/refresh/route.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && for c in refresh_post_only refresh_same_origin_guard; do grep -Fq "$c" src/app/api/auth/refresh/route.spec.ts || exit 1; done && echo POST_ONLY_SAME_ORIGIN_OK'` → exit 0, stdout `POST_ONLY_SAME_ORIGIN_OK`.
- [ ] **AC7 — Cross-site refresh neither refreshes nor rotates, and no CSRF token is introduced. (R5)** Pass bar: `bash -c 'cd apps/web && npx jest --config jest.config.cts src/app/api/auth/refresh/route.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && grep -Fq "cross_site_no_rotation" src/app/api/auth/refresh/route.spec.ts && ! grep -rni "csrf" apps/web/src/app/api/auth/refresh/ && echo CROSS_SITE_OK'` → exit 0, stdout `CROSS_SITE_OK`.
- [ ] **AC8 — Expiry discriminator is emitted; other errors stay generic. (R6)** Pass bar: `bash -c 'grep -Fq "access_token_expired" apps/web/src/app/api/auth/session/route.ts apps/web/src/app/api/auth/refresh/route.ts && grep -Fq "expiry_401_code" apps/web/src/app/api/auth/session/route.spec.ts && echo DISCRIMINATOR_OK'` → exit 0, stdout `DISCRIMINATOR_OK`.
- [ ] **AC9 — No numeric lifetime is accepted or pinned. (R7)** Pass bar: `bash -c '! grep -rniE "maxAge|expiresIn|ttl|[0-9]+ *\* *[0-9]+ *\* *1000" apps/web/src/app/api/auth/session/route.ts apps/web/src/app/api/auth/refresh/route.ts && echo NO_NUMERIC_TTL'` → exit 0, stdout `NO_NUMERIC_TTL`.
- [ ] **AC10 — Composed evidence token is pasted at close. (R8)** Pass bar: after AC1–AC9 are green, append the literal `COMPOSED_416C_OK` to `tmp/tkt-416c/composed-evidence.txt` and to this ticket's `## Verification`, then run `bash -c 'awk "/^## Verification/{v=1;next} /^## /{v=0} v" docs/tickets/TKT-416c-refresh-cookie-and-bff-consumer.md | grep -Fq COMPOSED_416C_OK && echo TOKEN_416C_PRESENT'` → exit 0, stdout `TOKEN_416C_PRESENT`. At cut the token is absent — RED by design.
- [ ] **AC11 — Scoped web gates are green. (R1–R5)** Pass bar: `bash -c 'cd apps/web && npx tsc --noEmit -p tsconfig.json && npx eslint src/app/api/auth/session/route.ts src/app/api/auth/session/route.spec.ts src/app/api/auth/refresh/route.ts src/app/api/auth/refresh/route.spec.ts && echo WEB_STATIC_OK'` → exit 0, stdout `WEB_STATIC_OK`.

## Verification

Commands run and their evidence. Nothing is green at cut; every row is owed at close.

| AC | Owner | Command | Owed evidence at close |
| -- | ----- | ------- | ---------------------- |
| AC1–AC9 | frontend-qa | the exact bars in the AC lines | exit + stdout pasted verbatim, including the `Tests:` lines with nonzero passed counts |
| AC10 | frontend-dev | section-scoped `COMPOSED_416C_OK` grep | exit 0, stdout `TOKEN_416C_PRESENT` |
| AC11 | frontend-qa / frontend-lead | `tsc` + scoped `eslint` | exit 0, stdout `WEB_STATIC_OK` |
| Static + review | frontend-lead | `npx tsc --noEmit`, `npx eslint <paths>`, code review | exit 0; grade `A`/`A+` with seven criteria in `## Audit` |

Note: a bare jest exit 0 is not a pass bar here — on this tree jest exits 0 when a `-t` selection matches nothing. Every bar requires a `Tests:` summary line with a nonzero passed count and no `failed` token.

## Audit (QA result + close-out, binding on new tickets)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-416c)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-416c-refresh-cookie-and-bff-consumer.md | 2026-11-29 | <short SHA> |

## Risks / open questions

- **TTL numbers BLOCKED by both owners.** [TKT-239](TKT-239-jwt-validator-rotation-rehearsal.md) and [TKT-243](TKT-243-enrollment-revocation-sizing.md) are the evidence prerequisites; a lettered ADR-017 sibling (architect-authored, reviewed, user-accepted) ratifies values. Session-only fallback needs no number; no remembered production configuration until ratification.
- **ADR-023 Valkey promotion.** No cache key is written by this BFF; promotion needs all four conditions and a lettered amendment.
- **Formal SESSION timing pin.** The BFF does not assert a propagation duration; the cross-site and tenancy negatives are structural.
- **TLS transport auth (ADR-042).** No non-local deployment; the refresh route is exercised with local jest fakes only.
- **Contract handoff to 416d.** `code: 'access_token_expired'` is the sole trigger discriminator; if 416c changes it, 416d's AC1 fails by construction. Both tickets carry the same pin.
- **Dispatch.** Pre-flight is owed before any dev lane starts; this cut changes no status beyond `draft`.
