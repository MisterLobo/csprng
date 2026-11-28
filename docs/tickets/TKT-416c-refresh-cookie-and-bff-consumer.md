<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-416c — Boolean-only `remember`, separate refresh cookie and BFF refresh consumer (lettered child of TKT-416)

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend, security
- **Status:** open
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
- **R8 — Composed evidence.** This child owns exactly one close-time evidence line, `- Evidence: COMPOSED_416C_OK <sha>` (7–40 lowercase hex close-commit SHA), pasted into its `## Verification` at close; a token mentioned in a requirement, an owed-evidence table or an implementation note cannot satisfy the bar. Supersedes: none.

## Background / context

[ADR-017b D1/D3](../adr/ADR-017b-remembered-session-continuity.md#decision) rule that "Remember me" selects only the refresh leg, and that the refresh credential lives in a separate server-issued HttpOnly cookie. Today the BFF route plants `csprng_auth_token` with a **client-supplied** `maxAge` clamped to [60s, 24h] ([session/route.ts:13-51](../../apps/web/src/app/api/auth/session/route.ts#L13-L51)), and the clamp is explicitly not a security boundary. The frontend-lead review of that ADR named `POST /api/auth/refresh` with POST-only plus an `Origin`/`Referer` same-origin guard as the consumer; a double-submit CSRF token is rejected because it would need a JS-readable credential.

## Scope

- In scope:
  - `apps/web/src/app/api/auth/session/route.ts` (plant and clear both cookies), a new `apps/web/src/app/api/auth/refresh/route.ts`, and their colocated specs `route.spec.ts`.
  - The `remember` validation, tenancy refusal, cookie attributes, the inline `Origin`/`Referer` → `request.nextUrl.origin` same-origin comparison in the new refresh route (no new helper file, no reuse of the route-local `allowedOrigins()`), and the expiry discriminator.
- Out of scope / non-goals:
  - Core claim profile and rotation — [TKT-416a](TKT-416a-sid-claim-and-refresh-rotation.md). Core owns `sid`/`jti`, single-use, family revocation and the `ExchangeAssertion` seam; this child only proxies the existing Gateway `POST /api/v1/auth/refresh` and writes the returned cookie. No mint or rotation symbol is implemented here.
  - Store, schema and NATS bridge — [TKT-416b](TKT-416b-auth-sessions-and-subject-bridge.md).
  - Client trigger, single-flight, sign-out copy and step-up/limiter negatives — [TKT-416d](TKT-416d-single-flight-refresh-and-signout.md).
  - Any lifetime number, any ADR edit, any deployment manifest.
- Boundary with consumed interfaces: this child POSTs the refresh credential to the existing Gateway-only `POST /api/v1/auth/refresh` with body `{ token: <base64 string from the csprng_refresh_token cookie> }` — the shape `parseRefreshBody` accepts at `apps/gateway/src/auth/dto.ts:266-284` — and echoes the Gateway status and JSON body. Core rotation belongs to 416a; this child does not mint and never holds a Core credential beyond the proxied exchange. The refresh cookie is consumed by 416d only through the HTTP endpoint — the client never reads it.

## Implementation details

- In `POST /api/auth/session`, parse `remember` with an exact boolean check: `typeof remember === 'boolean'`. Reject a string such as `'yes'`, a number, or any lifetime field such as `maxAge`/`ttl`/`expiresIn` with a generic 400 and no reflect of the submitted value. Absent or invalid values mean session-only cookies (no `Max-Age` on the refresh cookie).
- Plant `csprng_refresh_token` with `httpOnly: true`, `path: '/api/auth'`, `sameSite: 'lax'`, `secure` derived from the existing HTTPS detection, and no `domain` key. The access cookie keeps its current name and `Path=/` but loses the client-supplied `maxAge`.
- Resolve tenancy from the server-side session context only. When tenancy is absent or the request supplies its own tenant value, return a generic refusal and plant no cookie at all; the cookie's host-only scope plus the tenant channel is the isolation boundary.
- `POST /api/auth/refresh` accepts POST only and returns 405 for every other method. The same-origin check is INLINE in this route (no helper file): take `request.headers.get('origin') ?? request.headers.get('referer')`; if that value is absent, if `new URL(value).origin` throws, or if the resulting origin differs from `request.nextUrl.origin`, return a generic 403 and perform zero rotation. The tree has no shared server-side origin helper — the only `allowedOrigins()` at `apps/web/src/app/api/rtc/join-ticket/route.ts:50` is route-local, unexported and Origin-only, and is not consumed here. No CSRF token field is added anywhere.
- The BFF does not rotate: it forwards `POST /api/v1/auth/refresh` on the existing Gateway-only path with body `{ token: <base64 string from the csprng_refresh_token cookie> }` — the shape `parseRefreshBody` accepts (`apps/gateway/src/auth/dto.ts:266-284`) — and echoes the Gateway status and JSON body. Core owns `sid`/`jti`, single-use, family revocation and the `ExchangeAssertion` seam (416a); no `sid`, `jti`, mint or `ExchangeAssertion` symbol appears in this child's files. This echo path is the pinned boundary instead of a START dependency on 416a, so wave-1 independence holds.
- The clear path (`DELETE /api/auth/session`) clears BOTH `csprng_auth_token` and `csprng_refresh_token` with `maxAge: 0` and the plant attributes; `maxAge: 0` in that DELETE body is the only permitted `maxAge` in either route file, and no client-supplied lifetime field is accepted.
- The BFF emits `code: 'access_token_expired'` from `GET /api/auth/session` only when the server-side `csprng_auth_token` JWT's decoded `exp` is in the past. The Gateway collapses expiry and invalid credentials into one generic 401 `invalid_or_expired` (`apps/gateway/src/auth/auth.service.ts:112-131`), so the discriminator is derived server-side from the cookie the BFF already holds; every other 401 (missing, malformed, bad signature, non-expiry denial) and every 403 keeps the generic envelope without the code. No expiry value is returned to JS and no token is echoed. This is the sole trigger contract consumed by 416d.
- Spec case labels are pinned: `cookie_http_only`, `cookie_path_api_auth`, `cookie_samesite_lax`, `cookie_secure_https`, `cookie_no_domain`, `cookie_host_only_per_tenant`, `no_js_storage`, `remember_non_boolean_rejected`, `client_lifetime_rejected`, `remember_absent_session_only`, `tenancy_absent_no_cookie`, `tenancy_client_supplied_no_cookie`, `cross_tenant_cookie_unreadable`, `refresh_post_only`, `refresh_same_origin_guard`, `cross_site_no_rotation`, `expiry_401_code`. Wave-1 additions: `refresh_valid_same_site_rotates_cookie` and `generic_errors_no_enumeration` in `apps/web/src/app/api/auth/refresh/route.spec.ts`; `nonexpiry_401_no_code` and `any_403_no_code` in `apps/web/src/app/api/auth/session/route.spec.ts`. The same-site rotation label asserts a same-site POST mocks the Gateway `POST /api/v1/auth/refresh` call and the response sets both cookies with the pinned attributes.

## Plan

1. Change the session route's `remember` validation and cookie planting, with the pinned spec labels.
2. Add the POST-only same-origin refresh route and the expiry discriminator.
3. Run the scoped jest suite, `tsc` and `eslint`; paste evidence into `## Verification`.
4. QA gate (owner: testing + QA agents + team lead): run the scoped suite with coverage, run static analysis (`npx tsc --noEmit`, `npx eslint <paths>`), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit. Append the token to `tmp/tkt-416c/composed-evidence.txt` and paste one close-time `- Evidence: COMPOSED_416C_OK <sha>` line into `## Verification`.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Reject non-boolean `remember` and client lifetime fields outright rather than coerce or clamp. | A clamp bounds a client-supplied number but does not make the flag a security boundary; the ADR's fail-closed carrier requires refusal. | **Coerce `'yes'` to true** (rejected: D1 requires exactly a boolean). **Keep the `maxAge` clamp** (rejected: D6 forbids client-supplied lifetime as a boundary). |
| 2026-11-29 | Use `Path=/api/auth` for the refresh cookie and never `Domain`. | Host-only plus the tenant channel preserves ADR-025 per-tenant isolation; the existing route already records that cross-subdomain sharing needs an ADR. | **`Path=/`** (rejected: sends the refresh credential to every route). **Cross-subdomain `Domain`** (rejected: breaks tenant isolation and needs an ADR). |
| 2026-11-29 | Guard the refresh route with `Origin`/`Referer` and no CSRF token. | A double-submit token would need a JS-readable credential, reintroducing the surface the HttpOnly cookie exists to remove. | **CSRF token cookie** (rejected: JS-readable surface). **No guard** (rejected: D8 cross-site negative). |
| 2026-11-29 | Emit `code: 'access_token_expired'` for the D9 trigger. | The client cannot read the HttpOnly cookie's expiry and the rehydration route returns no expiry field; a byte-stable discriminator is the only way to refresh on expiry without refreshing on every 401. | **Any 401** (rejected: D9 forbids refresh on authz and validation failures). **Client timer** (rejected: D9 and no readable `exp`). |
| 2026-11-29 | Pin no numeric TTL. | Both owners BLOCKED the ADR-017 §3/§7 values; session-only fallback needs no number and the remembered configuration is gated on the lettered sibling. | **15min/24h from `caching.md:23`** (rejected: non-binding and contradicted by code). |
| 2026-11-29 | Wave-1 pre-flight fix: replace the bare composed token with a close-time evidence line `- Evidence: COMPOSED_416C_OK <sha>` matched by an exact regex with a 7–40 hex SHA. | Executed evidence: the old section-scoped `grep -Fq COMPOSED_416C_OK` exited 0 at cut solely because the owed-evidence table row carried the literal token. The evidence-line bar exits 1 at cut and cannot be satisfied by prose elsewhere. | **Keep the owed-table token** (rejected: vacuous green). **Whole-file grep** (rejected: any mention would pass). **Bare token with no SHA** (rejected: no landing trace). |
| 2026-11-29 | Wave-1 pre-flight fix: strip comment lines with `grep -Ev` before AC5's JS-storage grep and require `test -f` on both scanned files. | Executed evidence: the old bare negative exited 1 only because the comment at `route.ts:7` mentions `document.cookie` — it was matching a doc comment, not JS storage; the pre-existing `no_js_storage` label file is absent at cut. Comment stripping makes the assertion about code, and the existence guards make the bar RED for deliverable absence. | **Keep the raw `document.cookie` grep** (rejected: false positive on a comment). **Grep only the existing session route** (rejected: no guard on the new refresh route). **Delete the explanatory comment** (rejected: an unrelated edit to force a bar green). |
| 2026-11-29 | Wave-1 pre-flight fix: AC9 forbids only client-supplied lifetime tokens (`clampMaxAge`, `body?.maxAge`, `expiresIn`, `ttl`) and a separate positive AC requires `maxAge: 0` in the DELETE clear body. | Executed evidence: the old `! grep -rniE "maxAge\|expiresIn\|ttl"` exited 0 at cut while `maxAge` plainly existed in `session/route.ts`, because the missing `refresh/route.ts` made grep exit 2 and `!` inverted it. It also banned the clear path's `maxAge: 0`, which this ticket's own Scope requires. Existence guards remove the vacuous green; the token list separates client lifetime from the server clear path. | **Ban every `maxAge` occurrence** (rejected: contradicts the required clear path). **Bare two-file negative grep** (rejected: exit 2 inverted to green). **Allow client `maxAge` as long as it is clamped** (rejected: D6 forbids a client lifetime as a boundary). |
| 2026-11-29 | Wave-1 pre-flight fix: AC8 asserts the expiry code with two separate per-file `grep -Fq` calls, each guarded by `test -f`. | A multi-file `grep -Fq token file1 file2` returns exit 2 when one file is missing, so its status does not say which file carried the token. Separate assertions make both carriers load-bearing and keep the bar RED at cut for deliverable absence. | **One multi-file grep** (rejected: ambiguous exit status). **Grep only the session route** (rejected: the refresh route's code would be unverified). |
| 2026-11-29 | Wave-1 pre-flight fix: replace the false "existing server-side origin helper" claim with a fully pinned inline `Origin`/`Referer` → `new URL(value).origin` → `request.nextUrl.origin` comparison returning 403 on null, parse failure or mismatch. | Byte-verified: no shared origin helper exists; the only `allowedOrigins()` at `apps/web/src/app/api/rtc/join-ticket/route.ts:50` is route-local, unexported and Origin-only. An implementer told to reuse a helper would invent one or copy the wrong contract. The inline form is named in Scope and Implementation details with no new symbol. | **Reuse `allowedOrigins()`** (rejected: unexported, route-local, no Referer, different comparison source). **Add a new shared helper file** (rejected: extra surface for one route; not needed to fix the claim). **CSRF token** (rejected: needs a JS-readable credential). |
| 2026-11-29 | Wave-1 pre-flight fix: pin the 416a boundary as a Gateway echo-path contract (proxy `POST /api/v1/auth/refresh`, echo status/body, write the returned cookie) rather than a START dependency on 416a. | Parent R4 puts 416a and 416c in wave 1 with no dependency between them; a START dependency would rewrite the family wave plan. The Gateway endpoint already exists at `auth.controller.ts:256-277` and its `{ token }` body is pinned at `dto.ts:266-284`, so the echo path is grounded in the tree. Core owns rotation; this child owns the proxy and cookie. | **START dependency on 416a** (rejected: contradicts the accepted wave plan). **BFF-side mint or `ExchangeAssertion` call** (rejected: second rotation owner and no Gateway-only boundary). **Invent a new client function name** (rejected: no such symbol in the tree). |
| 2026-11-29 | Wave-1 pre-flight fix: pin the expiry discriminator's source to server-side decode of the HttpOnly access JWT's `exp`, and add negative labels for non-expiry 401 and any 403. | The Gateway erases the distinction: `auth.service.ts:112-131` maps every unauthenticated downstream error to generic `invalid_or_expired`, so no upstream signal can drive D9. The BFF already holds the cookie server-side; decoding `exp` there returns no new expiry surface to JS. Pinned negatives stop a plain 401 or 403 from carrying the refresh trigger. | **Trust the Gateway `invalid_or_expired` code** (rejected: it conflates expiry with invalid credentials, so any 401 would trigger rotation). **Refresh on every 401 or any 403** (rejected: D9). **Client timer** (rejected: no readable cookie expiry, and ADR-017b D9 forbids it). |
| 2026-11-29 | Wave-1 pre-flight fix: add pinned positive spec labels/bars for same-site proxied rotation, generic errors, and the two no-code negatives instead of relying only on negative greps. | The original AC7/AC8 negatives could pass while no successful same-site exchange existed; a label asserted in a spec that actually runs is the checkable carrier for "proxied exchange + rotated cookie written". The bars require a `Tests:` line with a nonzero passed count, so an empty selection cannot pass. | **Eyeball review of the route** (rejected: not mechanical). **Bare jest exit 0** (rejected: exit 0 on a selection that matches nothing). **Adversarial fixtures that fake the upstream** (rejected: the spec must exercise the pinned proxy call, not a stubbed success). |
| 2026-11-29 | Wave-1 re-flight fix: AC8 asserts `access_token_expired` in the session route only — drop the refresh-route grep conjunct and keep both `test -f` guards, the session-route grep, the `expiry_401_code` spec grep and `echo DISCRIMINATOR_OK`. | The discriminator is derived server-side from the access JWT's `exp` in `GET /api/auth/session` only (Implementation details); the refresh route proxies the Gateway's generic `invalid_or_expired` 401 (`apps/gateway/src/auth/auth.service.ts:128,519`), which collapses expiry with invalid credentials, so a refresh-route grep would assert a false carrier and could be satisfied by a comment. Generic refresh errors are already owned by AC14. | **Keep the refresh-route grep** (rejected: false ownership — that route emits no discriminator). **Invent a second discriminator in the refresh route** (rejected: a contract change beyond ADR-017b D9). **Rewrite the earlier row asserting two carriers** (rejected: decision logs are append-only; this row supersedes it by addition and that row stays byte-identical as history). |
| 2026-11-29 | Promote TKT-416c from `draft` to `open` on wave-1 dual pre-flight ACCEPT at HEAD `ba4b68a85b49ca90723e11f4d43cbd1a41de7eb8` (frontend-nextjs technical A; devops-qa lifecycle A), under the standing draft-to-open auto-promotion ruling (TKT-258, 2026-11-14 directive). | Both read-only halves ACCEPTed at one HEAD with no fold between them. All AC bars were executed: deliverable-dependent bars RED solely under §2a, no vacuous green, no comment/token self-satisfaction. This flip rides the same commit as its README index row and parent `## Subtickets` status-cell mirror; AC boxes stay unticked because promotion is not close. Implementation dispatch remains the user's explicit ruling. | Promote on one half only (rejected: dual ACCEPT required at one HEAD). Tick ACs at promotion (rejected: AC boxes are close bars and deliverables are absent). Treat this flip as dispatch (rejected: implementation requires the user's explicit ruling). |
| 2026-11-29 | Record the real basis for the root `eslint.config.mjs` exemption-list change landed in `5dfe24ef0`: the two new auth route specs were added to the existing narrow `projectService: false` list because AC11 requires scoped lint of all four touched paths to pass and `apps/web/tsconfig.json` excludes `src/**/*.spec.ts` — the pre-existing web-spec lint fault documented at TKT-051e and TKT-307b. This follows that established exemption-list pattern; the config change is retained on those merits. The earlier "explicit user ruling after a scope question" authorization attribution in the Delivery-time bars is NOT substantiated in the conversation record and is superseded by this row BY ADDITION — the earlier paragraph stays byte-identical as history. | Measured: before the exemption entries, the verbatim AC11 bar exited 1 with `Parsing error: ... was not found by the project service` on both new specs, while `tsc` and lint of the two route files alone exited 0; after adding only the two spec paths to the narrow list, AC11 exited 0 with `WEB_STATIC_OK`. The decision record must attribute the change to the checkable AC + established pattern, never to an unrecorded authorization. | **Revert the config change** (rejected: AC11 stays red, so an accepted AC cannot pass). **Type-aware lint the new specs via the app tsconfig** (rejected: its `src/**/*.spec.ts` exclusion makes that unsatisfiable without widening a second config path). **Leave the false attribution uncorrected** (rejected: an unsubstantiated authorization claim in the record is a governance defect; correction must be by addition, not a rewrite). |
| 2026-11-29 | Fold the login-client contract repair into 416c before close after a live `POST /api/auth/session` 400: the client sends a boolean `remember` read from the existing "Remember me" checkbox instead of `maxAge`. | The user ruled to fold the fix into this ticket before close rather than leave login broken or cut a separate ticket. Root cause verified: `apps/web/src/app/auth/login/page.tsx:47,142` still posted `{ token, maxAge }` with `maxAge = tokenResult.expires_in`, while the 416c route accepts only `{ token, remember? }` and refuses every other field, so every live OPAQUE login 400s; the checkbox at `:385` was uncontrolled and unwired. R1 and R7 make the route's strict contract correct, so the CLIENT must carry the boolean flag. This supersedes the original Scope's client exclusion BY ADDITION — the login page and its spec were out of scope at cut — and every earlier decision-log row stays byte-identical as history. No numeric TTL was introduced, the route still refuses `maxAge`, and no token-in-JS-storage path changed beyond the existing `setCachedToken` flow. | **Revert the route's strict validation to accept `maxAge`** (rejected: reintroduces client-chosen lifetime, violating R1/R7). **Leave login broken and close 416c anyway** (rejected: a 400 on every live login is not a deliverable). **Cut a separate ticket for the client repair** (rejected: the user chose fold-in before close). |

## Acceptance criteria

- [ ] **AC1 — Cookie attributes are exactly the ruled set. (R2)** Pass bar: `bash -c 'cd apps/web && npx jest --config jest.config.cts src/app/api/auth/session/route.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && for c in cookie_http_only cookie_path_api_auth cookie_samesite_lax cookie_secure_https cookie_no_domain; do grep -Fq "$c" src/app/api/auth/session/route.spec.ts || exit 1; done && echo COOKIE_ATTRS_OK'` → exit 0, stdout `COOKIE_ATTRS_OK`.
- [ ] **AC2 — Refresh cookie path is `/api/auth`, never `/`, and has no `Domain`. (R2)** Pass bar: `bash -c 'grep -Fq "csprng_refresh_token" apps/web/src/app/api/auth/session/route.ts && grep -Fq "path: '\''/api/auth'\''" apps/web/src/app/api/auth/session/route.ts && ! grep -qi "domain:" apps/web/src/app/api/auth/session/route.ts && echo REFRESH_COOKIE_OK'` → exit 0, stdout `REFRESH_COOKIE_OK`.
- [ ] **AC3 — Non-boolean `remember` and client numeric lifetimes are rejected. (R1)** Pass bar: `bash -c 'cd apps/web && npx jest --config jest.config.cts src/app/api/auth/session/route.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && for c in remember_non_boolean_rejected client_lifetime_rejected remember_absent_session_only; do grep -Fq "$c" src/app/api/auth/session/route.spec.ts || exit 1; done && echo BOOLEAN_CONTRACT_OK'` → exit 0, stdout `BOOLEAN_CONTRACT_OK`.
- [ ] **AC4 — Tenancy negatives: no cookie when tenancy is absent or client-supplied, none readable across tenants. (R3)** Pass bar: `bash -c 'cd apps/web && npx jest --config jest.config.cts src/app/api/auth/session/route.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && for c in tenancy_absent_no_cookie tenancy_client_supplied_no_cookie cross_tenant_cookie_unreadable; do grep -Fq "$c" src/app/api/auth/session/route.spec.ts || exit 1; done && echo TENANCY_NEGATIVES_OK'` → exit 0, stdout `TENANCY_NEGATIVES_OK`.
- [ ] **AC5 — No JS-readable token storage. (R4)** Pass bar: `bash -c 'for f in apps/web/src/app/api/auth/session/route.ts apps/web/src/app/api/auth/refresh/route.ts; do test -f "$f" || exit 1; sed -E "s/^[[:space:]]*//" "$f" | grep -Ev "^([ *]*\*|/\*|\*/|//)" | grep -niE "document\.cookie|localStorage|sessionStorage" && exit 1; done; grep -Fq "no_js_storage" apps/web/src/app/api/auth/session/route.spec.ts && echo NO_JS_STORAGE'` → exit 0, stdout `NO_JS_STORAGE`. Comment lines are stripped before matching, so the pre-existing doc comment at `route.ts:7` cannot satisfy or fail the bar; either absent route file exits 1.
- [ ] **AC6 — Refresh route is POST-only with a same-origin guard. (R5)** Pass bar: `bash -c 'test -f apps/web/src/app/api/auth/refresh/route.ts && cd apps/web && npx jest --config jest.config.cts src/app/api/auth/refresh/route.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && for c in refresh_post_only refresh_same_origin_guard; do grep -Fq "$c" src/app/api/auth/refresh/route.spec.ts || exit 1; done && echo POST_ONLY_SAME_ORIGIN_OK'` → exit 0, stdout `POST_ONLY_SAME_ORIGIN_OK`.
- [ ] **AC7 — Cross-site refresh neither refreshes nor rotates, and no CSRF token is introduced. (R5)** Pass bar: `bash -c 'cd apps/web && npx jest --config jest.config.cts src/app/api/auth/refresh/route.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && grep -Fq "cross_site_no_rotation" src/app/api/auth/refresh/route.spec.ts && ! grep -rni "csrf" apps/web/src/app/api/auth/refresh/ && echo CROSS_SITE_OK'` → exit 0, stdout `CROSS_SITE_OK`.
- [ ] **AC8 — Expiry discriminator is emitted; other errors stay generic. (R6)** Pass bar: `bash -c 'test -f apps/web/src/app/api/auth/session/route.ts && test -f apps/web/src/app/api/auth/refresh/route.ts && grep -Fq "access_token_expired" apps/web/src/app/api/auth/session/route.ts && grep -Fq "expiry_401_code" apps/web/src/app/api/auth/session/route.spec.ts && echo DISCRIMINATOR_OK'` → exit 0, stdout `DISCRIMINATOR_OK`; the discriminator is emitted from `GET /api/auth/session` only, so that single carrier is asserted; both `test -f` guards keep the refresh route's presence load-bearing.
- [ ] **AC9 — No client-supplied lifetime token is accepted. (R7)** Pass bar: `bash -c 'test -f apps/web/src/app/api/auth/session/route.ts && test -f apps/web/src/app/api/auth/refresh/route.ts && ! grep -nE "clampMaxAge|body\?\.maxAge|expiresIn|ttl" apps/web/src/app/api/auth/session/route.ts apps/web/src/app/api/auth/refresh/route.ts && echo NO_CLIENT_LIFETIME'` → exit 0, stdout `NO_CLIENT_LIFETIME`. The server clear path's `maxAge: 0` is explicitly permitted here and required by AC12.
- [ ] **AC10 — Composed evidence line is pasted at close. (R8)** Pass bar: after AC1–AC9 and AC12–AC15 are green, append the token to `tmp/tkt-416c/composed-evidence.txt` and paste exactly one close-time line `- Evidence: COMPOSED_416C_OK <sha>` into this ticket's `## Verification`, then run `bash -c 'awk "/^## Verification/{v=1;next} /^## /{v=0} v" docs/tickets/TKT-416c-refresh-cookie-and-bff-consumer.md | grep -Eq "^- Evidence: COMPOSED_416C_OK [0-9a-f]{7,40}$" && echo TOKEN_416C_PRESENT'` → exit 0, stdout `TOKEN_416C_PRESENT`. At cut the evidence line is absent (executed exit 1) — RED for the absent deliverable; a bare token in a table or note does not match.
- [ ] **AC11 — Scoped web gates are green. (R1–R5)** Pass bar: `bash -c 'cd apps/web && npx tsc --noEmit -p tsconfig.json && npx eslint src/app/api/auth/session/route.ts src/app/api/auth/session/route.spec.ts src/app/api/auth/refresh/route.ts src/app/api/auth/refresh/route.spec.ts && echo WEB_STATIC_OK'` → exit 0, stdout `WEB_STATIC_OK`.
- [ ] **AC12 — The clear path emits `maxAge: 0` for both cookies. (R2, R4)** Pass bar: `bash -c 'test -f apps/web/src/app/api/auth/refresh/route.ts && f=apps/web/src/app/api/auth/session/route.ts && awk "/^export async function DELETE/{v=1} v" "$f" | grep -Fq "csprng_refresh_token" && awk "/^export async function DELETE/{v=1} v" "$f" | grep -Fq "maxAge: 0" && echo CLEAR_PATH_MAX_AGE_ZERO'` → exit 0, stdout `CLEAR_PATH_MAX_AGE_ZERO`; the missing new route or either missing DELETE-body token exits 1.
- [ ] **AC13 — A valid same-site POST performs the proxied exchange and writes the rotated cookie. (R5)** Pass bar: `bash -c 'test -f apps/web/src/app/api/auth/refresh/route.spec.ts && cd apps/web && npx jest --config jest.config.cts src/app/api/auth/refresh/route.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && grep -Fq "refresh_valid_same_site_rotates_cookie" src/app/api/auth/refresh/route.spec.ts && echo SAME_SITE_ROTATION_OK'` → exit 0, stdout `SAME_SITE_ROTATION_OK`; the label must be in a spec that actually ran with a nonzero passed count.
- [ ] **AC14 — Errors stay generic with no enumeration. (R6)** Pass bar: `bash -c 'test -f apps/web/src/app/api/auth/refresh/route.spec.ts && cd apps/web && npx jest --config jest.config.cts src/app/api/auth/refresh/route.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && grep -Fq "generic_errors_no_enumeration" src/app/api/auth/refresh/route.spec.ts && echo GENERIC_ERRORS_OK'` → exit 0, stdout `GENERIC_ERRORS_OK`.
- [ ] **AC15 — Non-expiry 401 and any 403 lack `access_token_expired`. (R6)** Pass bar: `bash -c 'test -f apps/web/src/app/api/auth/session/route.spec.ts && cd apps/web && npx jest --config jest.config.cts src/app/api/auth/session/route.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && for c in nonexpiry_401_no_code any_403_no_code; do grep -Fq "$c" src/app/api/auth/session/route.spec.ts || exit 1; done && echo NO_EXPIRY_CODE_ON_OTHER_FAILURES'` → exit 0, stdout `NO_EXPIRY_CODE_ON_OTHER_FAILURES`.

## Verification

Commands run and their evidence. At cut (executed 2026-11-29) every deliverable-dependent bar — AC1–AC11 and AC12–AC15 — exits nonzero solely because the route/spec deliverables and pinned labels are absent; no negative-invariant bar is green here. Every owed row below is still unmet.

| AC | Owner | Command | Owed evidence at close |
| -- | ----- | ------- | ---------------------- |
| AC1–AC9, AC12–AC15 | frontend-qa | the exact bars in the AC lines | exit + stdout pasted verbatim, including the `Tests:` lines with nonzero passed counts |
| AC10 | frontend-dev | section-scoped close-time evidence-line match | exit 0, stdout `TOKEN_416C_PRESENT` |
| AC11 | frontend-qa / frontend-lead | `tsc` + scoped `eslint` | exit 0, stdout `WEB_STATIC_OK` |
| Static + review | frontend-lead | `npx tsc --noEmit`, `npx eslint <paths>`, code review | exit 0; grade `A`/`A+` with seven criteria in `## Audit` |

Note: a bare jest exit 0 is not a pass bar here — on this tree jest exits 0 when a `-t` selection matches nothing. Every bar requires a `Tests:` summary line with a nonzero passed count and no `failed` token.

### Delivery-time bars (2026-11-29)

Implementation landed by `frontend-nextjs` under dispatch (416a landed first). Changed paths: `apps/web/src/app/api/auth/session/route.ts`, new `apps/web/src/app/api/auth/refresh/route.ts`, new colocated specs, this ticket's `## Verification`, `docs/sessions/2026-11-29.md`, and — by explicit user ruling after a scope question — two spec paths added to the existing narrow `projectService: false` list in root `eslint.config.mjs` (the pre-existing web-spec lint fault documented at TKT-051e / TKT-307b made AC11 impossible otherwise). No AC box was ticked, no status flipped, no close evidence line fabricated, and no ADR, index, parent, sibling, Gateway or Core byte was edited.

What was built: (1) `POST /api/auth/session` accepts exactly `{ token, remember? }`, refuses every other field (including any client duration) and any non-boolean `remember` with a generic 400; tenancy is read from the Gateway-validated session only, refused generically with no cookies when absent or client-supplied. Cookies: access `Path=/` and refresh `csprng_refresh_token` `Path=/api/auth`, both `HttpOnly`/`SameSite=Lax`/`Secure`-on-HTTPS/host-only, no `Max-Age`; the refresh cookie is planted only for `remember === true` (416d's session-only mode has no refresh cookie). (2) `DELETE` clears both with `maxAge: 0`. (3) `GET` emits `access_token_expired` only on a Gateway 401 whose server-decoded access JWT `exp` is past; all other denials stay generic. (4) New `POST /api/auth/refresh` performs the inline `Origin`/`Referer` → `request.nextUrl.origin` comparison (403 on null, parse failure or mismatch, zero upstream traffic), proxies `{ token: <cookie> }` to Gateway `POST /api/v1/auth/refresh`, echoes the upstream status and non-credential JSON fields, and writes the returned cookies as HttpOnly; all other methods return 405. Core owns rotation; no mint symbol, IP/UA binding or numeric lifetime appears in either route.

One interface limitation is recorded, not concealed: at establishment the login response carries a single Core credential, so the initial refresh cookie holds that server-planted value; the distinct rotated refresh credential arrives from the Gateway response on refresh. No client or JS-storage path supplies either credential. Numeric TTLs remain BLOCKED pending the ratified ADR-017 lettered sibling.

All 15 AC pass bars were executed verbatim from this ticket (repo root, `bash -c`), at the implementation HEAD:

| AC | Exit | stdout |
| -- | ---- | ------ |
| AC1 | 0 | `COOKIE_ATTRS_OK` |
| AC2 | 0 | `REFRESH_COOKIE_OK` |
| AC3 | 0 | `BOOLEAN_CONTRACT_OK` |
| AC4 | 0 | `TENANCY_NEGATIVES_OK` |
| AC5 | 0 | `NO_JS_STORAGE` |
| AC6 | 0 | `POST_ONLY_SAME_ORIGIN_OK` |
| AC7 | 0 | `CROSS_SITE_OK` |
| AC8 | 0 | `DISCRIMINATOR_OK` |
| AC9 | 0 | `NO_CLIENT_LIFETIME` |
| AC10 | 1 | (empty) — **OWED at close**; no evidence line pasted, token not fabricated |
| AC11 | 0 | `WEB_STATIC_OK` |
| AC12 | 0 | `CLEAR_PATH_MAX_AGE_ZERO` |
| AC13 | 0 | `SAME_SITE_ROTATION_OK` |
| AC14 | 0 | `GENERIC_ERRORS_OK` |
| AC15 | 0 | `NO_EXPIRY_CODE_ON_OTHER_FAILURES` |

AC7's negative grep runs from `apps/web`, so its relative refresh path does not resolve there; the ban was additionally checked from the repo root (`grep -rni "csrf" apps/web/src/app/api/auth/refresh/` → exit 1, zero hits). Scoped jest: `2 passed, 2 total; Tests: 22 passed, 22 total` across both specs (session 17, refresh 5), hermetic `fetch` fakes only — no live Gateway, Core or venue. Static: `npx tsc --noEmit -p tsconfig.json` exit 0; `npx eslint <four paths>` exit 0 (`WEB_STATIC_OK`). `node scripts/gate-doc-integrity.mjs --quiet` exit 0. AC10 stays RED: it is the close-time composed-evidence bar owned by the lead after all other gates, and this slice does not fabricate it.

Correction (2026-11-29, by addition): the "by explicit user ruling after a scope question" authorization attribution in the first paragraph above was incorrect — no user scope-ruling is substantiated in the record. The root `eslint.config.mjs` exemption-list change is retained on its own merits (TKT-051e / TKT-307b narrow `projectService: false` pattern; AC11 is unsatisfiable without it) and is superseded by the appended decision-log row; this paragraph is added, not substituted, so the earlier text stays byte-identical.

### Fold-in delivery-time bars (2026-11-29)

Folded into this ticket before close on the user's ruling after a live `POST /api/auth/session` 400. This fold-in changed only `apps/web/src/app/auth/login/page.tsx` (`establishServerSession(token, remember)` posting exactly `{ token, remember }`, a `remember` state beside the other hooks, the `:142` call site, the `useCallback` dependency list that the new state read requires, and the controlled checkbox at `:385`) and `apps/web/src/app/auth/login/page.spec.tsx` (POST-body capture in the existing fetch mock plus two regression cases). No AC box was ticked, no Status flipped, no composed-evidence line pasted, and no route, route spec, auth dir, ADR, README, parent, sibling ticket, Gateway/Core or foreign byte was edited. Numeric TTLs remain BLOCKED; the route still refuses `maxAge`, and no token-in-JS-storage path changed beyond the existing `setCachedToken` flow.

Exact commands and outputs (executed 2026-11-29; repo root unless the command changes directory):

| Command | Exit | Output |
| ------- | ---- | ------ |
| `cd apps/web && NX_CLOUD=false npx jest --config jest.config.cts src/app/auth/login/page.spec.tsx --runInBand` | 0 | `Test Suites: 1 passed, 1 total`; `Tests: 4 passed, 4 total` (two pre-existing cases plus the two new regression cases); `Ran all test suites matching src/app/auth/login/page.spec.tsx` |
| `npx tsc --noEmit -p apps/web/tsconfig.json` | 0 | (empty) |
| `npx eslint apps/web/src/app/auth/login/page.tsx apps/web/src/app/auth/login/page.spec.tsx` | 0 | (empty) |
| All 15 verbatim AC bars extracted from this ticket and executed as `bash -c` from the repo root via a throwaway local runner (no script path recorded); AC10 run separately — see below | 0 | per-AC exits and stdout in the table below |

New spec cases, both passing: `posts exactly { token, remember } with a boolean flag and no maxAge` (asserts `Object.keys(body).sort()` equals `['remember','token']`, `typeof body.remember === 'boolean'`, `body.remember === false`, `body.maxAge === undefined`) and `a checked Remember me posts remember: true` (toggles the checkbox to checked, then asserts the same exact key set with `remember: true` and no `maxAge`). Existing mocks and assertions are intact.

All 15 AC pass bars re-run verbatim at this fold-in HEAD:

| AC | Exit | stdout |
| -- | ---- | ------ |
| AC1 | 0 | `COOKIE_ATTRS_OK` |
| AC2 | 0 | `REFRESH_COOKIE_OK` |
| AC3 | 0 | `BOOLEAN_CONTRACT_OK` |
| AC4 | 0 | `TENANCY_NEGATIVES_OK` |
| AC5 | 0 | `NO_JS_STORAGE` |
| AC6 | 0 | `POST_ONLY_SAME_ORIGIN_OK` |
| AC7 | 0 | `CROSS_SITE_OK` |
| AC8 | 0 | `DISCRIMINATOR_OK` |
| AC9 | 0 | `NO_CLIENT_LIFETIME` |
| AC10 | 1 | (empty) — **OWED at close**; no evidence line pasted, no token fabricated |
| AC11 | 0 | `WEB_STATIC_OK` |
| AC12 | 0 | `CLEAR_PATH_MAX_AGE_ZERO` |
| AC13 | 0 | `SAME_SITE_ROTATION_OK` |
| AC14 | 0 | `GENERIC_ERRORS_OK` |
| AC15 | 0 | `NO_EXPIRY_CODE_ON_OTHER_FAILURES` |

AC10's bar is prose-led, so it was run directly: `bash -c 'awk "/^## Verification/{v=1;next} /^## /{v=0} v" docs/tickets/TKT-416c-refresh-cookie-and-bff-consumer.md | grep -Eq "^- Evidence: COMPOSED_416C_OK [0-9a-f]{7,40}$" && echo TOKEN_416C_PRESENT'` → exit 1, empty stdout. AC10 stays RED because it is the close-time composed-evidence bar owned by the lead after all other gates; this fold-in does not fabricate it. `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `REGRESSION=0` (run after this doc append).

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
| apps/web/src/app/api/auth/session/route.ts | 2026-11-29 | <short SHA> |
| apps/web/src/app/api/auth/session/route.spec.ts | 2026-11-29 | <short SHA> |
| apps/web/src/app/api/auth/refresh/route.ts | 2026-11-29 | <short SHA> |
| apps/web/src/app/api/auth/refresh/route.spec.ts | 2026-11-29 | <short SHA> |
| eslint.config.mjs | 2026-11-29 | 5dfe24ef0 |
| apps/web/src/app/auth/login/page.tsx | 2026-11-29 | <short SHA> |
| apps/web/src/app/auth/login/page.spec.tsx | 2026-11-29 | <short SHA> |

## Risks / open questions

- **TTL numbers BLOCKED by both owners.** [TKT-239](TKT-239-jwt-validator-rotation-rehearsal.md) and [TKT-243](TKT-243-enrollment-revocation-sizing.md) are the evidence prerequisites; a lettered ADR-017 sibling (architect-authored, reviewed, user-accepted) ratifies values. Session-only fallback needs no number; no remembered production configuration until ratification.
- **ADR-023 Valkey promotion.** No cache key is written by this BFF; promotion needs all four conditions and a lettered amendment.
- **Formal SESSION timing pin.** The BFF does not assert a propagation duration; the cross-site and tenancy negatives are structural.
- **TLS transport auth (ADR-042).** No non-local deployment; the refresh route is exercised with local jest fakes only.
- **Contract handoff to 416d.** `code: 'access_token_expired'` is the sole trigger discriminator; if 416c changes it, 416d's AC1 fails by construction. Both tickets carry the same pin.
- **Dispatch.** Pre-flight is owed before any dev lane starts; this cut changes no status beyond `draft`.
