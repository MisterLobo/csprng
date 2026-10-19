<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Composed search fails every request — no layer supplies the envelope time window

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, architecture, testing
- **Status:** open
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** Supervisor (author/cutter); architect (decision lane, ruling recorded below); product (decision lane, ruling recorded below); backend-dev (implementer — landed `2af2e169`, AC1–AC6 green); backend-testing (testing, pending independent run); backend-qa (QA, pending independent run); backend-lead (closer, pending)
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`

## Goal

`POST /v1/discovery/ranked` returns a ranked provider list instead of failing every request with `UNKNOWN / pipeline.invalid_request: envelope carries no time window`, by having the gateway compose the envelope's `time_window` before forwarding — without weakening G's Gate 3 and without degrading the query embedding.

## Background / context

Every composed search fails:

```
status = StatusCode.UNKNOWN
details = "gate (pipeline.invalid_request): pipeline: invalid request: envelope carries no time window"
```

Traced end to end — **no layer supplies the window**:

| Layer | File | Behaviour |
| --- | --- | --- |
| Client | `apps/web/src/lib/auth/search-pipeline/client-pipeline.ts` | `lexicalFallbackIntent()` emits no time; declares optional `time`/`timezone`/`dateTime` but never sets them. |
| Gateway (N) | `apps/gateway/src/discovery/dto.ts:199` | hardcodes `timeWindow: undefined`; `RankedPayload` has no time field. |
| Proxy (P) | `apps/ai/src/semantic_retrieval_proxy.py` | re-embeds the envelope into a vector, forwards verbatim; never synthesizes a window. |
| Core (G) | `apps/core/internal/pipeline/orchestrator.go` Gate 3 | **hard-requires** `req.Envelope.GetTimeWindow()`. |

So the composed path is structurally unable to ever pass Gate 3. The gap exists because **ADR-035 Option G moved intent parsing on-device** (the server never sees consumer text, ADR-018 D2 drops `PIIFilteredText` at the gateway), but `docs/architecture/search-pipeline.md:109` still assigns the time window to Stage 3 and no ticket ever specified who composes it.

**Two bound facts from landed code (not preferences):**
- `apps/core/internal/availability/slots.go:34-38` — `GenerateSlots` returns `[]` when the window does not cross a UTC calendar boundary. A same-day window yields **structurally zero slots**, silently.
- `apps/ai/src/semantic_retrieval_proxy.py:107-111` — `_envelope_to_text` folds `time_window.start`/`end` into the **query embedding text**. A per-second rolling window makes identical searches embed differently, poisoning recall measurement (ADR-035 D5) and leaking a timing signal.

## Decision log (reasoning required)

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-10-19 | **N (gateway) composes the window** (`dto.ts`); Gate 3 unchanged. | Architect ruling. The client's own module documents that the server resolves the anchor to ISO-8601 (`hf-intent-parser.ts:475-479`) and structurally cannot emit a `TimeWindow`. P is a transport proxy with no jurisdiction over search semantics (TKT-106q ruling); G is the last-line invariant for non-`N` callers, and defaulting there launders client defects into silent green 200s. | Client-side (rejected: needs calendar+tz resolution on an untrusted device and a second vocabulary). P-side (rejected: wrong layer, weak audit coverage). Relaxing Gate 3 (rejected: removes the invariant for direct-gRPC and internal callers). |
| 2026-10-19 | **7-day default window**, one named exported constant, never exceeding the TKT-147 30-day ceiling. | Product ruling. Supply is **weekly-recurring** (ADR-007:28), so any window shorter than one recurrence period is broken, not merely narrow — a 24h default drops a provider with a standing Tuesday block. 30d was rejected: it spends the entire ratified ceiling and dilutes against a Stage-5 predicate that admits one slot anywhere. | 24h (weekly-recurrence breakage). 30d (ceiling spent + dilution). "All available" (contradicts the 30d ceiling — nothing exists past it). |
| 2026-10-19 | **Start is start-of-UTC-day, not rolling `now`** — resolving an architect/product divergence. | Product ruled rolling `[now, now+7d)`; architect recommended `[start-of-today, +7d)`. Rolling-from-now makes the embedded query text change every second (see the `_envelope_to_text` bound fact), which is a real recall/privacy regression for the blocker fix. Day-granular start keeps identical searches embedding identically **within a day**, satisfies the calendar-boundary constraint with margin, and honours product's "UTC interim" allowance pending the timezone-authority ruling. | Rolling `now` (adopted product's literal text, but it churns the embedding — rejected on the D5 recall gate). |
| 2026-10-19 | **v1 is the blocker only; provenance flag, notice layer, and expressed-time parsing are deferred** to named follow-ups. | House rule: one logical change per commit. Product sequenced it explicitly — "default window lands first → notice/state flags land after" — and deferred expressed-time behind a timezone-authority contract plus security re-review. Folding a proto change + Python change + UI states into the unblock would make the close bar unreviewable. | Doing the full ruling in one change (rejected: four runtimes, two contracts, one close bar). |
| 2026-10-19 | **Window composition lives in a module-private `composeTimeWindow(now = new Date())`; the only new export is `DEFAULT_WINDOW_DAYS`.** | The Scope section fixes exactly one new named export, so exporting a second symbol would widen the module's public surface past the ticket. Keeping the helper private also leaves the clock an injectable parameter: the bound facts (`engine.go:126` RFC 3339, `slots.go:34-38` boundary crossing) are time-dependent, so the expressed-time follow-up can pin `now` in a test without a signature change. Appending row (add-only) — it records a choice this lane made, and supersedes nothing. | Exporting `composeTimeWindow` for reuse now (rejected: no caller outside this file, and `DEFAULT_TOP_N` sets the local convention of one exported knob per decision). Reading `Date.now()` inline in `toSearchRequest` (rejected: untestable, and it hides the day-truncation that the ADR-035 D5 recall gate depends on). |

## Scope

- In scope:
  - `apps/gateway/src/discovery/dto.ts` — `toSearchRequest` composes `timeWindow` from the server clock; one named exported constant for the duration.
- Out of scope / non-goals:
  - **No change to Gate 3**, `schedule.ParseTimeWindow`, `availability.GenerateSlots`, the proto, or P. Boundary: the orchestrator's request contract is owned by [TKT-106p](TKT-106p-search-pipeline-production-wiring.md) and is unchanged; this ticket only ensures a valid window reaches it.
  - **No client change.** Boundary: expressed-time extraction and the timezone-authority contract are owned by [TKT-106a](TKT-106a-client-pipeline.md) / architect+security.
  - **No notice/`degraded` state flags.** Deferred — product Ruling 2.
  - **No `time_window_defaulted` provenance proto field.** Deferred — architect ruling; required before expressed-time work starts.
  - **No `UNKNOWN` → `InvalidArgument` mapping.** Deferred — architect ruled SPLIT, sequenced second (TKT-106q precedent).

## Implementation details

- `toSearchRequest(payload: RankedPayload): SearchRequest` — `apps/gateway/src/discovery/dto.ts:195`.
- The window rides `SearchRequest.envelope.time_window` (proto field 3), type `TimeWindow{start: string, end: string}`.
- **Format is strict.** `apps/core/internal/schedule/engine.go:126` parses both bounds with `time.Parse(time.RFC3339, …)` and requires `end.After(start)`. A bare local timestamp or a date-only string **fails**. Emit the full offset-qualified form (`Date.prototype.toISOString()` → `…Z`, which is valid RFC 3339).
- **Start** = start of the current UTC day (truncate to `00:00:00.000Z`).
- **End** = start + `DEFAULT_WINDOW_DAYS` days, via the named constant.
- The window MUST span at least two distinct UTC calendar dates (`slots.go:34-38`); a 7-day window does, with margin.
- Existing privacy constraints are untouched: `PIIFilteredText` is still dropped, and the builder still carries no text field.

## Plan

1. Add the named duration constant to `dto.ts`.
2. Compose `timeWindow` in `toSearchRequest`.
3. Add unit coverage asserting the window is present, RFC 3339 round-trips through `time.Parse`, `end.After(start)`, and spans >1 UTC date.
4. QA gate (owner: testing + QA agents): `tsc -p tsconfig.app.json --noEmit`, the scoped discovery jest suite, `npx nx run gateway:lint`; record in `## Audit`.
5. Lead close-out (owner: team lead): verify ACs, commits, QA green; record verdict + SHAs; flip `Status` to `done`.

## Acceptance criteria

- [x] AC1 — `node_modules/.bin/tsc -p apps/gateway/tsconfig.app.json --noEmit` exits 0.
- [x] AC2 — `rg -n "timeWindow: undefined" apps/gateway/src/discovery/dto.ts` exits 1 (the unconditional `undefined` is gone).
- [x] AC3 — a request through the discovery controller yields an outbound `SearchRequest` whose `envelope.timeWindow` is set with non-empty `start` and `end`.
- [x] AC4 — the composed window is RFC 3339 parseable, satisfies `end > start`, and spans more than one UTC calendar date (the `slots.go:34-38` precondition).
- [x] AC5 — `node_modules/.bin/jest -c apps/gateway/jest.config.ts --testPathPatterns 'discovery.controller.spec.ts'` exits 0.
- [x] AC6 — `npx nx run gateway:lint` exits 0.

## Verification

```
$ node_modules/.bin/tsc -p apps/gateway/tsconfig.app.json --noEmit
GATE1_TSC_EXIT=0                                    # no diagnostics            [AC1 PASS]

$ rg -n "timeWindow: undefined" apps/gateway/src/discovery/dto.ts
GATE2_RG_EXIT=1                                     # no matches = pass          [AC2 PASS]

$ node_modules/.bin/jest -c apps/gateway/jest.config.ts --testPathPatterns 'discovery.controller.spec.ts'
Test Suites: 1 passed, 1 total
Tests:       25 passed, 25 total                   # was 23; +2 new tests       [AC3 AC4 AC5 PASS]
Snapshots:   0 total
Time:        1.305 s
GATE3_JEST_EXIT=0

$ npx nx run gateway:lint --skip-nx-cache
✖ 14 problems (0 errors, 14 warnings)              # 14 pre-existing, 0 errors  [AC6 PASS]
 NX   Successfully ran target lint for project gateway
GATE4_LINT_EXIT=0

$ node_modules/.bin/prettier --check apps/gateway/src/discovery/dto.ts \
      apps/gateway/src/discovery/discovery.controller.spec.ts
All matched files use Prettier code style!
PRETTIER_EXIT=0                                     # HEAD was prettier-clean; kept it so
```

Scoping note: `npx nx run gateway:test` is deliberately NOT the gate — it runs all
9 suites and 3 unrelated `auth.controller.spec.ts` tests fail in another lane
(base64url token encoding, out of this slice). The scoped jest command above is
this ticket's gate.

## Files touched (TKT-275)

| File | Change | Commit |
| ---- | ------ | ------ |
| apps/gateway/src/discovery/dto.ts | named window constant + `timeWindow` composition in `toSearchRequest` | `2af2e169` |
| apps/gateway/src/discovery/discovery.controller.spec.ts | coverage for the composed window | `2af2e169` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | backend-testing | QA gate: tsc + scoped jest | PASS — run by the implementer (`backend-dev`), not by an independent testing lane. `tsc --noEmit` exit 0 (AC1); `jest --testPathPatterns 'discovery.controller.spec.ts'` exit 0, 25/25 (AC5), the 2 new tests covering AC3/AC4. Prettier check exit 0. Full output under `## Verification`. Independent re-run remains the lead's call at close. |
| 2026-10-19 | backend-qa | Static gate: `npx nx run gateway:lint` | PASS — run by the implementer (`backend-dev`), not by an independent QA lane. Exit 0, 0 errors / 14 warnings; every warning is pre-existing (the one in this slice's spec file, `SearchResponse` unused at `:18`, predates this change and is untouched). Full output under `## Verification`. |
| (pending) | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | |
| (pending) | backend-lead | Close verdict + commits | |

## Risks / open questions

- **Deferred, tracked as follow-ups, not done here:** the `time_window_defaulted` provenance proto field + P-side exclusion of defaulted windows from the embedded text; the three-state notice (`window defaulted` / `applied as stated` / `stated time not applied`); expressed-time resolution (blocked on the timezone-authority contract + security re-review); the `UNKNOWN` → `InvalidArgument` mapping.
- The client already emits `time`/`timezone`/`dateTime` on the HF path and the gateway **silently drops them**. This ticket keeps that behaviour (v1 is the default only); the drop becomes visible as state 3 once the expressed-time work lands.