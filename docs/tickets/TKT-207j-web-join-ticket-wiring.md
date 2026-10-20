<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207j — Web join-ticket auto-obtain from the signal mint + reconnect re-auth

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend, security
- **Status:** draft (pre-flight review pending)
- **Responsible agent:** frontend-dev (web RTC surfaces; parent TKT-207)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-10-20); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Created:** 2026-10-20 (lettered into the TKT-207 family per user direction; re-cut from a same-day-freed precursor family — see the [parent row 20](TKT-207-live-session-connect.md) and `docs/sessions/2026-10-20.md`)
- **Linked sessions:** `docs/sessions/2026-10-20.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207i](TKT-207i-signal-join-ticket-plane.md) (the mint must honor `?room=` and unique `jti` before the primary pages consume it)

## Goal

The primary session surfaces (`/conference/[roomId]`, `/session/[roomId]`) obtain a fresh join ticket automatically from the signal runtime's on-demand mint on every connection attempt — no paste on the primary path — and a socket auto-reconnect can never replay a consumed `jti`, so the generic `connect_error: "unauthorized"` never fires for the legitimate flow.

## Background / context

Diagnosis (carried from the defect report via the freed precursor family; full evidence in [parent row 20](TKT-207-live-session-connect.md) and `docs/sessions/2026-10-20.md`): at HEAD the web surfaces are paste-only (`conference:395,1030,1096`; `session:457,995-1009`) and pass a frozen `auth: { ticket }` object into `io()` (`transport.ts:67-79`), which `socket.io-client` replays verbatim on every auto-reconnect while the server consumes `jti` at first success (`auth.rs:211,221-231`). For THIS fix the ticket source is the minter that exists — signal's own dev endpoint, `GET {NEXT_PUBLIC_SIGNAL_URL}/mint?room=<roomId>` returning `{"ticket": string}` (`initialize_socketio.rs:11-48`), CORS-permissive (`:86`). The production issuance shape (a gateway route per ADR-022's Core-mints posture, or otherwise) is [TKT-207l](TKT-207l-mint-authority-adr.md)'s open decision and NOT this child's call.

## Scope

- In scope:
  - `apps/web/src/lib/rtc/transport.ts`: `auth` option becomes the `socket.io-client` per-attempt auth-callback form, fetching a fresh mint ticket from the signal `/mint` endpoint on EVERY connection attempt.
  - The rtc lib gains `fetchJoinTicket(roomId)` helper: `GET ${NEXT_PUBLIC_SIGNAL_URL}/mint?room=${encodeURIComponent(roomId)}`, no cache.
  - `/conference/[roomId]` + `/session/[roomId]`: Join flow auto-fetches (paste input + gate removed from these two pages); `/loop-debug` keeps paste (dev-only debug surface).
  - Vitest coverage for the auth callback + page join flow.
- Out of scope / non-goals:
  - The mint endpoint itself (207i), manifests (207k), the mint-authority design (207l).
  - E2E/live venue proof (parent AC50 via [TKT-207g](TKT-207g-integration-loop-close.md)); this child's bars are hermetic.
  - Auth/login session handling changes (the Core JWT session is untouched — the mint dev flow does not carry user identity; that is ADR-022b/207l territory).
- Boundary statements:
  - Consumes the signal `/mint` response contract (pinned here and its 207i implementation): 200 `{"ticket": string}`; 403 when `CSPRNG_DEV_ISSUER` ≠ 1.
  - Consumes the landed connector shape (`transport.ts:67-79`) — owns only what the `auth` option carries.
  - Consumes both pages' join-flow structure — owns only the fetch → auth → connect path.

## Implementation details

- **Transport auth callback (pinned):** `auth: (cb) => { void fetchJoinTicket(roomId).then(t => cb({ ticket: t.ticket })).catch(() => cb({})) }` — callback invoked on EVERY new connection attempt (incl. auto-reconnects), so each attempt presents a never-consumed `jti`. On fetch failure `cb({})` → deterministic server denial → existing error copy.
- **Ticket fetch helper (pinned):** GET (the mint is a GET endpoint), no ticket value ever logged or persisted (no `localStorage`/`sessionStorage`); no retry loop — each attempt fetches fresh.
- **Page join flow (pinned):** paste gate removed from the two primary pages; Join → connector connect → callback fetches. No double fetch for the first attempt.
- **No URL transport (pinned):** ticket value travels only in socket `auth` (+ the fetch response). The `?room=` query to `/mint` carries a ROOM id, never a ticket (`ADR-022:147` discipline preserved — the ruled-out shape is `?ticket=`).

## Plan

1. Helper + transport callback + vitest bars (AC1).
2. Both pages: remove paste gate, wire fetch flow (AC2).
3. Reconnect pin (AC3).
4. frontend-testing/QA gates; lead close-out with SHAs.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-20 | **Re-cut from the same-day-freed precursor family's web child: ticket source for the dev flow = signal's on-demand `/mint` (the minter that exists); everything else (per-attempt callback, no cache, paste removal) carries** | The user reported the defect through the flow as it exists; the gateway route the precursor consumed existed in no decided-and-implemented design. Hermetic tests mock the fetch, so the wiring stays valid whichever way [TKT-207l](TKT-207l-mint-authority-adr.md)/ADR-022b settles mint authority (a future production source swaps one helper's URL/contract, not the callback shape). | Wait for production issuance to exist (rejected: the dev-flow defect is fixable now within the TKT-170 provenance posture; production shapes follow the ADR) |
| 2026-10-20 | Fresh ticket per connection attempt (auth callback), not a cached ticket reused within TTL | Server consumes `jti` at first success; a cached value replays on every reconnect and is refused — the exact reported symptom class. | Cache ticket until TTL (rejected: consumed on first success) |
| 2026-10-20 | On fetch failure hand `{}` to the callback | Keeps the connect lifecycle deterministic (denial → existing copy), no new client error state. | await + throw (rejected: unhandled rejection in the io options path) |
| 2026-10-20 | Remove the paste gate from the primary pages; keep paste on dev-only `/loop-debug` | Paste was the interim posture for a mint path that did not exist; with signal's mint reachable the primary flow must be credentialless-ux. | Keep paste everywhere (rejected: reintroduces the reported broken UX) |

## Acceptance criteria

- [ ] **AC1** — Auth callback fetches fresh per attempt: vitest asserts two invocations → two fetches → two distinct ticket values. Pass bar: `cd apps/web && npx vitest run src/lib/rtc/transport.test.ts --silent` exits 0 with at least one auth-callback test naming the fetch in its output.
- [ ] **AC2** — Primary pages credentialless: both pages have no paste-input gate; Join triggers connect whose callback performs the mint fetch. Pass bar: `rg -n 'Paste the Core-issued join ticket|Paste the invite ticket' apps/web/src/app/conference apps/web/src/app/session` exits 1, and `cd apps/web && npx vitest run src/app --silent` exits 0.
- [ ] **AC3** — Reconnect pin: a vitest test simulates two attempts on one connector and asserts a fresh mint fetch per attempt. Pass bar: `cd apps/web && npx vitest run src/lib/rtc/transport.test.ts --silent -t reconnect` exits 0 with the reconnect test in its output.
- [ ] **AC4** — No durable/URL ticket transport: `rg -n "localStorage|sessionStorage" apps/web/src/lib/rtc/` exits 1. Pass bar as written.
- [ ] **AC5** — Gates: `cd apps/web && npx tsc --noEmit && npx eslint src/lib/rtc src/app/conference src/app/session --max-warnings=0` exits 0. Pass bar as written.

## AC waivers

## Verification

## Files touched (TKT-207j)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207j-web-join-ticket-wiring.md | cut 2026-10-20 (this file) | TBD |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- `NEXT_PUBLIC_SIGNAL_URL` must be defined for the web runtime (207k wires the venue; in dev the loop-debug page's `NEXT_PUBLIC_DEV_ISSUER_URL ?? localhost:33001` pattern is the fallback reference — implementer reconciles the two env names in ONE documented choice, recorded in the decision log).
- `socket.io-client` auth-callback semantics: verify against installed `4.8.3` docs; if lacking, escalate rather than polyfilling.
- The dev mint's claims (`sub dev-peer`, tenant `dev-tenant`) do not carry the user's real identity — accepted for the dev flow (TKT-170 provenance posture); production identity binding is [TKT-207l](TKT-207l-mint-authority-adr.md).
