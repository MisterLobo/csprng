<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-305 — Discovery search ignores client timeWindow (slots always current date)

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, search
- **Status:** done
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-11-02
- **Linked tickets:** [TKT-275](TKT-275-search-envelope-time-window.md) (gateway composes the default window; deferred expressed-time consumption), [TKT-106a](TKT-106a-client-pipeline.md) (client resolves `timeWindow`; gateway consumption was the deferred slice)
- **Linked sessions:** `docs/sessions/2026-11-02.md`

## Goal

`POST /v1/discovery/ranked` returns provider availability slots whose instants fall in the window the caller actually requested, instead of always the current UTC day. Today the gateway composes its own 7-day window from `new Date()` and silently discards the client's `structuredEnvelope.timeWindow`, so every search's slots are anchored to "today" regardless of the requested day.

## Background / context

- The client pipeline (`apps/web/src/lib/auth/search-pipeline/client-pipeline.ts`) resolves a `ResolvedTimeWindow` and attaches it to `structuredEnvelope.timeWindow` (disposition `'search'`).
- The web proxy (`apps/web/src/app/api/discovery/ranked/route.ts`) forwards the body verbatim to the gateway.
- The gateway's `validateRankedPayload` (`apps/gateway/src/discovery/dto.ts`) never reads `structuredEnvelope.timeWindow`, and `RankedPayload` carries no time field, so the value is dropped at the boundary.
- `toSearchRequest` calls `composeTimeWindow()` with no argument, so `now = new Date()` (server clock) is used and the composed window is always `[start of current UTC day, +7 days)`.
- Core's `requestWindow` (`apps/core/internal/pipeline/orchestrator.go`) and `GenerateSlots` correctly use the window they receive, so the slots are correct for the (wrong, current-date) window — i.e. the defect is purely that the requested window never reaches core.

## Root cause

`apps/gateway/src/discovery/dto.ts`:
- `validateRankedPayload` does not extract `timeWindow` from the envelope.
- `RankedPayload` has no `timeWindow` field.
- `toSearchRequest` ignores any caller window and calls `composeTimeWindow()`.

## Exact fix

1. Add an optional `timeWindow?: { start: string; end: string }` (or the proto `TimeWindow`) field to `RankedPayload`.
2. In `validateRankedPayload`, read `envelope.timeWindow`; validate it is an object with string `start` and `end` (bounded, RFC 3339 shape). Carry it into `RankedPayload` when valid; drop/ignore when absent or malformed (fail-safe, never 500).
3. In `toSearchRequest`, prefer the caller's window when it parses via `schedule.ParseTimeWindow` semantics (RFC 3339, `end.After(start)`); otherwise fall back to `composeTimeWindow()`. Do not weaken Gate 3 — an invalid/absent window must still produce a valid composed default so core never sees a nil window.
4. Keep `composeTimeWindow` as the fallback and `DEFAULT_WINDOW_DAYS` as the only new-ish exported knob; do not change the proto, core, or P.

## Scope

- In scope: `apps/gateway/src/discovery/dto.ts` only (`validateRankedPayload`, `RankedPayload`, `toSearchRequest`).
- Out of scope: proto, core, P (AI), web. No change to `composeTimeWindow`'s day-granular shape.

## Acceptance criteria

- [x] **AC1 — a request carrying a valid `timeWindow` forwards it verbatim.** Pass bar: `cd apps/gateway && bunx jest src/discovery/dto.spec.ts -t 'forwarded'` → passing.
- [x] **AC2 — an absent/malformed `timeWindow` falls back to the composed default.** Pass bar: `cd apps/gateway && bunx jest src/discovery/dto.spec.ts` → passing.
- [x] **AC3 — gateway type-checks.** Pass bar: `cd apps/gateway && npx tsc --noEmit -p tsconfig.app.json` → exit 0.
- [x] **AC4 — discovery suite green.** Pass bar: `cd apps/gateway && bunx jest src/discovery` → exit 0 (56 tests).

## Files touched (TKT-305)

- `apps/gateway/src/discovery/dto.ts` — only file changed.
- `docs/tickets/TKT-305-...md` — this ticket.

## Implementation details

- `RankedPayload.timeWindow?: TimeWindow` carries the client-supplied window.
- `validateRankedPayload` extracts `envelope.timeWindow` with a shape check only (object with string `start` and `end`); drops it when absent or shape-invalid (fail-safe, never 500).
- `isClientTimeWindowValid` checks RFC 3339 shape + `Date.parse` validity + `end > start`.
- `toSearchRequest` prefers `payload.timeWindow` when valid, otherwise `composeTimeWindow()`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-02 | RFC 3339 validity (shape + `Date.parse` + `end > start`) lives in `isClientTimeWindowValid`, consumed by `toSearchRequest`; boundary validation only shape-checks and drops malformed windows. | Fail-safe: a bad window never 500s the search and never reaches core; the composed default is always produced. | Rejecting malformed windows at the boundary (400) rejected: a client defect would surface as 400 instead of a graceful fallback. |

## Verification

```
npx tsc --noEmit -p tsconfig.app.json → exit 0
bunx jest src/discovery → exit 0
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-02 | backend-dev | tsc + jest | exit 0 |
| 2026-11-02 | backend-qa | dto.spec.ts (21 tests) | exit 0, all passing |
| 2026-11-02 | backend-lead | QA-stage code review (seven-criterion) | Grade A (pass). Commits a68b3888, e4c7e3f1, ef40c5c2, 67e0fded (all Refs: TKT-305). tsc exit 0; jest src/discovery 56 tests green; eslint 0 errors. Non-blocking: dead branch m[9]===undefined, regex duplication, 8 no-non-null-assertion warnings, stale AC pass-bar filter (fixed). |
| 2026-11-02 | backend-lead | Lead close-out | All 4 ACs ticked with green evidence; doc-integrity gate to be run as final gate. Status → done. |

## Risks / open questions

- **Risk (validation strictness).** A client-supplied window that fails RFC 3339 must not reach core (Gate 3 would reject the whole search). Fallback to the composed default is the fail-safe; never forward an unparseable window.
- **Risk (embedding churn).** Forwarding a per-request window changes the text `_envelope_to_text` embeds (TKT-275 bound fact). This is the intended behavior for expressed-time searches; the day-granular default remains for the no-window case.
- **Open question (timezone authority).** The client's window is already offset-qualified (RFC 3339). No tz re-derivation is performed server-side; the composed default stays UTC day-granular.