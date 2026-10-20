<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-286b — Web auto-ticket obtain + reconnect re-auth

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend, security
- **Status:** draft
- **Responsible agent:** frontend-dev (implementer; parent TKT-286)
- **Agents (lifecycle):** supervisor (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-10-20
- **Linked sessions:** `docs/sessions/2026-10-20.md`
- **Parent:** [TKT-286](TKT-286-join-ticket-issuance.md)

## Goal

The primary session surfaces (`/conference/[roomId]`, `/session/[roomId]`) obtain a fresh Core-minted join ticket automatically from the gateway route on every connection attempt — no paste step on the primary path — and a socket auto-reconnect can never replay a consumed `jti`, so the generic `connect_error: "unauthorized"` never fires for the legitimate flow.

## Background / context

Parent diagnosis: [TKT-286](TKT-286-join-ticket-issuance.md) Background §1 and §4. At HEAD the three web surfaces are paste-only (`conference:395,1030,1096`; `session:457,995-1009`; paste fields) and all three pass a frozen `auth: { ticket }` object into `io()` (`transport.ts:67-79`), which `socket.io-client` replays verbatim on every auto-reconnect while the server consumes `jti` at first success (`auth.rs:211,221-231`) — reconnect after a successful join refuses with "unauthorized".

## Scope

- In scope:
  - `apps/web/src/lib/rtc/transport.ts`: `auth` option changes from a static object to the `socket.io-client` per-attempt auth-callback form, fetching a fresh ticket from the gateway join-ticket route on EVERY connection attempt.
  - `/conference/[roomId]` and `/session/[roomId]` pages: Join flow auto-fetches a ticket from `POST /api/v1/sessions/:roomId/join-ticket` ([TKT-286a](TKT-286a-core-session-ticket-mint.md) route) on Join click (or on connect) instead of gating on a pasted value; the paste input + gate code is removed from these two pages.
  - `/loop-debug` keeps its paste field (dev-only page, already gated to dev builds) so the devissuer path stays debuggable.
  - Unit/vitest coverage for the transport auth callback and the page join flow (ticket fetch per attempt, no reuse).
- Out of scope / non-goals:
  - The mint route itself ([TKT-286a](TKT-286a-core-session-ticket-mint.md)) and anything signal-side (286c) or manifest-side (286d).
  - E2E/live venue proof (parent AC2 via [TKT-207g](TKT-207g-integration-loop-close.md)); this child's bars are hermetic (unit tests + typecheck + lint).
  - Auth/login session handling changes (cookie/token store untouched — the ticket fetch rides the existing authenticated session).
- Boundary statements:
  - Consumes [TKT-286a](TKT-286a-core-session-ticket-mint.md)'s pinned gateway route contract (`POST /api/v1/sessions/:roomId/join-ticket` → `{ticket, room_id, ttl_seconds}`; 401 on absent session; 502/503-family on backend down) — owns only the client side of that interface.
  - Consumes the landed connector shape (`transport.ts:67-79`, `io(url, { auth: ... })`) — owns only what the `auth` option carries, never the io()/transport wiring mechanics.
  - Consumes the session-card / error-copy structure of both pages — owns only the join flow path (fetch → auth → connect), not display code.

## Implementation details

- **Transport auth callback (pinned):** `connectSignaling(url, connector)`'s options object becomes `auth: (cb) => { void fetchFreshTicket(roomId).then(t => cb({ ticket: t.ticket })).catch(() => cb({})) }` — the callback form is documented `socket.io-client` behavior: invoked on EVERY new connection attempt (including Manager auto-reconnects), so each attempt presents a never-consumed `jti`. On fetch failure `cb({})` lets socket.io attempt with no ticket (server denies; the UI surfaces its existing error copy) rather than silently hanging the attempt.
- **Ticket fetch helper (pinned):** one helper, `fetchRoomJoinTicket(roomId): Promise<{ticket: string; roomId: string; ttlSeconds: number}>`, in the rtc lib; POST with `credentials: 'include'`; no ticket value ever logged or stored beyond the in-flight attempt (no `localStorage`/`sessionStorage`, no token-store coupling); retries are NOT built in — each connect attempt fetches fresh.
- **Page join flow (pinned):** Join button no longer requires a pasted ticket (input + `ticket.trim() !== ''` gate removed from both pages); on Join click the page calls the helper → passes it into the connector's auth callback for the INITIAL connection too (no double fetch needed: the callback fires for the first attempt as well). Error copy: existing `connect_error`-driven console + page error paths unchanged; no new user-facing strings beyond removing the paste placeholder.
- **No URL transport (pinned):** the ticket value travels only in the socket `auth` payload (and only via the fetch response); never `?ticket=`/query/`localStorage` (`ADR-022:147`, TKT-207c AC2).

## Plan

1. Transport callback change + helper + vitest bars (AC1).
2. Both pages: remove paste gate, wire Join → fetch → callback (AC2).
3. Regression pin: reconnect path obtains a fresh ticket (AC3).
4. frontend-testing: scoped vitest suites + tsc + eslint; QA records evidence.
5. Lead close-out with SHAs.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-20 | Fresh ticket per connection attempt (auth callback), not a cached ticket reused within TTL | The server consumes `jti` at first success; a cached value replays on every reconnect and is refused — the exact reported symptom class. `socket.io-client`'s callback form exists precisely for per-attempt credentials. | Cache ticket until TTL (rejected: consumed on first success; every reconnect after that is a guaranteed unauthorized) / server-side reuse window (rejected: weakens the pinned single-use control; parent decision log) |
| 2026-10-20 | On fetch failure hand `{}` to the callback instead of aborting the attempt | Keeps the connect lifecycle deterministic (one identical failure path — server denial → existing error copy) and avoids inventing a new client error state; a hung attempt is worse UX than a fast denial. | await + throw (rejected: unhandled rejection in the io options path; new error state without a design owner) |
| 2026-10-20 | Remove the paste gate from the primary pages; keep paste only on dev-only `/loop-debug` | The paste field was the interim posture for a mint path that did not exist; with issuance live the primary flow must be credentialless-ux. Keeping dev debug surfaces intact preserves the devissuer debugging path gated to dev builds. | Keep paste on all pages (rejected: reintroduces the broken UX this family exists to fix) / delete paste everywhere (rejected: removes the dev-path debug lever for one less text field) |

## Acceptance criteria

- [ ] **AC1** — Transport auth callback: vitest asserts the `auth` option invoke receives a fresh ticket per call (two invocations → two fetches → two distinct ticket values, no caching). Pass bar: `cd apps/web && npx vitest run src/lib/rtc/transport.test.ts --silent` exits 0 with at least one auth-callback test in its output.
- [ ] **AC2** — Primary pages credentialless: `/conference/[roomId]` and `/session/[roomId]` have no paste-input gate; Join triggers the helper then connects. Pass bar: `rg -n 'Paste the Core-issued join ticket|Paste the invite ticket' apps/web/src/app/conference apps/web/src/app/session` exits 1, and `cd apps/web && npx vitest run src/app --silent` exits 0.
- [ ] **AC3** — Reconnect pin: a vitest test simulates two connection attempts against one connector instance and asserts a fresh fetch per attempt (never the same ticket object twice). Pass bar: `cd apps/web && npx vitest run src/lib/rtc/transport.test.ts --silent -t reconnect` exits 0 with the reconnect test in its output.
- [ ] **AC4** — No URL/localStorage transport: `rg -n "ticket=|localStorage|sessionStorage" apps/web/src/lib/rtc/transport.ts apps/web/src/lib/rtc/` exits 1 (no query-string ticket, no persisted ticket). Pass bar as written.
- [ ] **AC5** — Gates: `cd apps/web && npx tsc --noEmit && npx eslint src/lib/rtc src/app/conference src/app/session --max-warnings=0` exits 0. Pass bar as written.

## AC waivers

## Verification

## Files touched (TKT-286b)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-286b-web-join-ticket-wiring.md | child cut (this file) | TBD |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- 286a's route is a hard input for AC2's tests; until it lands, tests can target the pinned contract with a mocked fetch (bar stays mechanically checkable without the route being live).
- `socket.io-client` versions pin the auth-callback semantics — verify against the installed `4.8.3` option docs during implementation; if the installed version lacks callback form, escalate rather than polyfilling.
