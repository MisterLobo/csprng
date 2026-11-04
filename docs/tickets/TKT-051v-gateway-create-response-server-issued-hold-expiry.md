<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051v — Immediate CreateBooking response carries server-issued `created_at` + hold expiry (countdown source of truth moves server-side)

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, booking, gateway
- **Status:** open
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (author/cutter), backend-dev (implementer), backend-testing (AC1/AC4/coverage gate), frontend-testing (AC2/AC3 gateway gate)
- **Created:** 2026-11-03
- **Linked sessions:** `docs/sessions/2026-11-03.md`
- **Parent:** TKT-051 (booking journey family; this child rides the same lane as TKT-051s/TKT-051u — gateway create-leg contract shape)

## Goal

A consumer who just placed a booking receives, in the immediate `CreateBooking` response, an engine-stamped `created_at` and a derived hold expiry, so the web hold countdown runs against server-issued values instead of showing the no-timer state (`"Booking placed — no expiry timer available."`).

## Background / context

TKT-304 made the create leg fire-and-forget: the immediate `CreateBooking` transition response answers before the saga persists, and core's immediate response carries `createdAt: ""` (live evidence: booking `dcb2c125-b0d2-48f3-b6b1-fea16bc2cd33`, gateway DEBUG capture 2026-11-02/03). The response shape is pinned at `proto/csprng/booking/v1/booking.proto:173-185` — `TransitionResponse.booking` is a `BookingView` (defined at `:132-155`) whose `created_at = 7` is simply unset pre-workflow. The web consumed that empty string through its expiry fallback and crashed (RangeError `Invalid time value`); the landed TKT-155b slice (`581047bd`) made the fallback null-safe, which surfaced the honest no-timer UI state the user now sees.

This child supplies the SERVER side of the contract gap already recorded in TKT-155b (decision row 2026-09-23: hold countdown is **display over server-issued expiry, never a client-owned timer**) and its comment block naming the contract gap. The engine-owned expiry value already exists server-side: `TimerAPendingExpiry = 15 * time.Minute` (`apps/core/internal/booking/saga.go:54-57`; `TimerBHoldExpiry = 48 * time.Hour` at `:59-63`).

## Scope

- In scope:
  - Proto: `BookingView` gains an optional derived expiry field (pinned shape in Implementation details), plus regenerated buf/grpc TS+Go artifacts if the repo's generator flow produces them.
  - Core: the immediate `CreateBooking` transition response stamps `created_at` (transition time, RFC3339 UTC) and sets the expiry field of its `BookingView`.
  - Gateway: `POST /v1/bookings` response envelope passes the expiry through alongside the strip-listed fields.
- Out of scope / non-goals:
  - **Web (`apps/web`)** — boundary: the consuming half is TKT-155b's (its landed slice already handles `expires_at ?? created_at` precedence and the no-timer fallback; once this child ships the fields the countdown should appear without further web edits — any needed web change is 155b's lane, stopped at a handoff line here).
  - Saga timers themselves (expiry *durations* and their engine timers are TKT-188b territory; this child only exposes their value on the transition response).
  - Other read legs' enrichment (GetBooking etc.) beyond what stamps the shared `BookingView` derivation — a follow-up, not scope creep here.

## Implementation details

Pinned contract decisions (implementer does not re-derive these):

- **Proto field:** `BookingView` gains `optional string hold_expires_at = 12;` after `slot_occupied` (comment: "Derived: engine-issued instant at which the PENDING/HELD hold expires (Timer-A/B value); absent when no expiry timer applies. Never stored."). Derived-fact semantics match `slot_occupied`'s precedent; RFC3339-UTC format matches `created_at`.
- **Derivation rule (core, transition-response builders in `apps/core/internal/server/booking_grpc.go` — `buildCreateBookingResponseFromReservation` (:429) and `buildCreateBookingResponse` (:458), today setting only id/status/slot stamps/provider_id):** `created_at` = transition instant (`time.Now().UTC().Format(RFC3339)`) for a FRESH transition; for an idempotent REPLAY the builders answer from the persisted record, whose `created_at` is the anchor (never re-stamped — the anchor is the record's stamp, not the build instant). `hold_expires_at` = anchor `created_at + TimerAPendingExpiry` when the answered status is `BOOKING_STATUS_PENDING`; `+ TimerBHoldExpiry` when `BOOKING_STATUS_HELD`; absent otherwise. Constants imported from `apps/core/internal/booking/saga.go:54-63` — consumed, not re-declared (package `internal/server` already imports `internal/booking`).
- **Reach scoping of the replay anchor (pinned — no in-flight invention):** the anchor rule applies wherever an answer is built from a record-bearing result. The PRODUCTION create route (`booking_grpc.go:148-164`) is fire-and-forget (TKT-304) and answers from a synthesized `CreationResult{BookingID, FinalStatus: PENDING}` (:160-163, status hardcoded; `NewBookingID()` per call at :143) — `Reservation` (saga.go:953-964) carries no `CreatedAt` and `CreationResult` (workflow.go:189) carries no stamp, so the record's stamp is discarded before any builder sees it. **Exposure accepted this child:** on the production route a replayed create answers a fresh full window from a fresh build stamp — consistent with the leg's existing fire-and-forget durability stance; closing it (threading a stamp through `Reservation`/`ReserveSlot`'s dedupe return and/or builder signatures) is follow-up hardening, NOT this child's scope. The immediate-response stamping (AC1's fresh cases) is unaffected.
- **Gateway envelope:** the simplified create envelope grows one field: `expires_at = booking.hold_expires_at` verbatim when present, absent when absent (comment citing ADR-039 D7/D17 minimal-exposure rationale and TKT-155b's contract-gap record as authorization). Emitted snake_case key `expires_at` matches the web's consumed booking view type.
- **Wire-shape risk gate:** the gateway's generated proto TS must expose field 12 — regenerate via the repo's buf flow if missing; regeneration is in scope only so far as the gateway needs to see the field.
- Boundary recap: core+gateway produce the values; web consumes them (TKT-155b); no ticket may fabricate the expiry client-side (TKT-155b decision row 2026-09-23).

## Plan

1. Implement the pinned contract production-side (core derivation + proto field + gateway forwarding), no web changes.
2. Testing agent runs the scoped suites (AC pass bars below) with coverage on touched core package(s) (60% internal/ floor).
3. Static gates per lane (Go: `go build ./...`, `go vet ./...`, `go tool staticcheck -checks SA1019 ./...` over touched paths; TS: `npx tsc --noEmit` + eslint on touched paths).
4. QA gate (owner: testing + QA agents + team lead): team lead performs the QA-stage code review — seven criteria, `A` floor, grade + findings in `## Audit`.
5. Lead close-out (owner: team lead): ACs ticked from executed bars, commits logged with SHAs in `## Audit`, `Status` flip in the same commit as the close verdict.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-03 | Ticket cut as TKT-051v (child of the TKT-051 booking-journey family) rather than a free number. | It rides the same lane and contract surface as TKT-051s/TKT-051u (gateway create-leg shape); the user directed the 051-family placement. | Standalone TKT-307 (superseded: same decision, different number; rejected for family cohesion). |
| 2026-11-03 | Expiry is a DERIVED BookingView fact (`hold_expires_at`), not a persisted column. | `TimerAPendingExpiry` is already engine-owned (saga.go:54-57) and applied as a timer; storing a second copy invites drift with gRPC-only write amplification. Proto-only change; no DB migration. | Persisted column (rejected: schema churn for a computable fact + Bun model/migration chain cost borne for nothing). |
| 2026-11-03 | Gateway emits `expires_at` mapped from `hold_expires_at`, absent when absent. | The web's consumed type names the field `expires_at`; renaming the wire key would force a 155b follow-up. Absent-not-null keeps the no-timer fallback intact on any non-PENDING/HELD edge. | Emitting always with a sentinel (rejected: fabricates a countdown on states without timers — splits brain with the engine). |
| 2026-11-03 | `created_at` stamped at transition-build time in the immediate response. | Fire-and-forget means no persisted row yet; the saga stamps the row at persistence — same source of truth materially. | Leaving `created_at` empty until persistence (rejected: that is the defect being fixed). |
| 2026-11-03 | Replay semantics: the anchor for `hold_expires_at` is the answer's `created_at` (build instant on a fresh transition, the persisted record's stamp on an idempotent replay) — never the replay's build instant. | The saga returns the EXISTING record on a same-key replay (saga.go:878), so a replay can answer HELD/CONFIRMED/EXPIRED long after the original create; deriving from the replay's now would yield `now + 48h` while the engine's real Timer-B is anchored at the original creation — the split-brain this ticket exists to prevent. The timers themselves stay 188b's lane; this row only pins which instant the derived value anchors to. | Re-stamping on replay (rejected: fabricates a fresh 48h window on every replayed response). |
| 2026-11-04 | Field number 13 supersedes the pinned 12: `hold_expires_at = 13` on BookingView, not 12. | Field 12 was taken by `booking_envelope = 12` (TKT-051q) after this ticket was cut — the Risks section's "field 12 unoccupied, verified at cut" no longer held at implementation time, and 13 is the next free number on the message; wire semantics, comment, and everything else follow the pinned shape unchanged. | Keeping 12 (rejected: reuses a live wire number and corrupts decoding of existing responses). |
| 2026-11-04 | The two create-response builders share one assembler (`buildCreateBookingResponseWith`) plus a `holdExpiryPtr` helper, instead of duplicating the stamp+derive logic in both. | Both builders performed byte-identical view assembly and the derivation rule is identical per answered status; one implementation removes builder drift between the fire-and-forget and direct legs (the exact drift class this ticket exists to close). | Duplicating the rule in both builders (rejected: two copies of the same anchor arithmetic to keep in sync). |
| 2026-11-04 | Gateway envelope built as a typed object with `expires_at` added conditionally, never emitted as always-present. | Absent-not-null keeps the pre-existing exact-keys spec and the web no-timer fallback green, and declaring the optional key at the construction site documents the wire shape where the next reader looks. | Emitting `expires_at` unconditionally (rejected: undefined leak on the JSON body, or a fabricated value on states without a timer). |
| 2026-11-04 | Gateway TS stub regenerated in the working tree only, not committed. | `src/proto/` is a gitignored build artifact under TKT-058 (only the two legacy TKT-051a files are tracked) and the staged-blob commit attempt tripped lint-staged's hide-unstaged-changes flow twice; the committed slice is proto source + Go stub + core + gateway controller, matching the TKT-290 stub-policy precedent. AC3's grep runs against the working tree and passes there. | Committing the regenerated TS (rejected: sweeps another lane's formatting churn and misattributes TKT-051q's `booking_envelope` lines, and never lands through the hook). |
| 2026-11-04 | AC2 bar-form mismatch recorded, bar NOT edited by the implementer. | The filtered jest summary reads `Tests: 34 skipped, 2 passed` — skipped-first ordering cannot match the bar's `^Tests:\s+[2-9]` anchor, so the bar as written exits 1 although both hold-expiry cases pass (`bunx jest src/booking -t "hold expiry forwarding"` → 2 passed, 0 failed). Bar edits belong to the testing/QA/lead lanes; a disclosed red bar beats a fabricated green one. | Silently editing the pinned bar (rejected: the implementer does not re-derive pinned terms). |
| 2026-11-04 | No migration: derived field only — migration-policy §0 scope review confirms out-of-scope. | The diff touches no models, no migration files, no stores: `hold_expires_at` is computed at response-build time from the engine's Timer constants and never persisted, so the Go-first chain never triggers. | Persisted column (rejected: already decided against at cut — schema churn for a computable fact). |
| 2026-11-04 | Two lint-staged automatic-backup stashes (767f8c5f, 35004f67) left in place, holding the whole dirty tree from the two failed `booking.ts` commit attempts; nothing dropped. | The backups duplicate live worktree state at capture time and `booking.ts` was restored from the backup byte-for-byte, but deleting a tree-sized snapshot that includes other lanes' uncommitted work, without its owners, is riskier than leaving a named stash entry. | Dropping the stashes (rejected: unrecoverable deletion of other lanes' work on my lane's unverified assumption of completeness). |
| 2026-11-04 | Testing gate verdict: AC1, AC3 and AC4 bars pass as written; AC2 literal bar fails as disclosed; no production code edited. | Independent re-runs from the named directories reproduce the implementer's numbers exactly: AC1 exit 0 with 4 PASS lines, AC4 build/vet/booking suite all exit 0, AC3 grep and tsc exit 0 on the working tree. AC2's pinned grep anchor never matches jest's skipped-first summary, so the literal bar exits 1 although both hold-expiry cases pass. Bar adjudication belongs to QA/lead, not this lane. | Editing the bar to make it green (rejected: pinned terms are not the testing lane's to rewrite). |
| 2026-11-04 | Field-number deviation CONFIRMED legitimate and recorded: field 12 is booking_envelope (TKT-051q), field 13 is hold_expires_at. | Proto BookingView at booking.proto lines 158-162 shows booking_envelope equals 12 immediately above hold_expires_at equals 13, and the 2026-11-04 supersession row records why 12 could not be reused. Reusing 12 would corrupt decoding of existing responses. The deviation is reported, not blessed by this lane; the ticket text is left for the lead to reconcile. | Keeping pinned 12 (rejected: reuses a live wire number). |
| 2026-11-04 | AC2 bar-form mismatch CONFIRMED as a separate fact from the test result: bar exits 1, cases pass 2 of 2. | `bunx jest src/booking -t hold expiry forwarding` exits 0 with summary line Tests: 34 skipped, 2 passed, 36 total. The pinned grep expecting the line to start with Tests followed by a passed count never matches because skipped is printed first; the piped grep exits 1 with no output. Both facts are recorded separately so the lead can fix the bar form without re-litigating the cases. | Treating the red bar as a test failure (rejected: the suite itself is green). |
| 2026-11-04 | Gateway TS stub CONFIRMED working-tree-only: AC3 is green on the working tree, not on a fresh clone. | `git ls-files apps/gateway/src/proto/` lists exactly the two legacy tracked files (availability.ts and booking.ts from f840ea19), `apps/gateway/.gitignore` ignores src/proto under TKT-058, and `git diff --stat` shows the regenerated booking.ts as an uncommitted working-tree modification carrying holdExpiresAt. The committed slice (4456abf9, 1d53dcd7, cddb4ba7) contains no TS stub, so a fresh checkout needs `npm run proto:generate` before AC3 can pass. | Committing the regenerated TS stub (rejected: outside the testing lane's scope and the implementer's recorded TKT-058 posture). |
| 2026-11-04 | Coverage recorded: internal/booking 78.1 percent and internal/server 71.9 percent, both above the 60 percent floor; full internal/server suite exit 1 on foreign failures. | `go test ./internal/booking/ -coverprofile` exits 0 at 78.1 percent. `go test ./internal/server/ -coverprofile` reports 71.9 percent but exits 1 on four failures in files this slice never touched: two live-venue store tests, one deny-path audit test and one composed-search audit test, the latter two failing because CSPRNG_RLS_TEST_DATABASE_URL is not set. These are pre-existing venue/environment failures, not TKT-051v regressions, and are named for the QA/lead lanes rather than absorbed. | Claiming the full server package green (rejected: the run is red on foreign tests). |

## Acceptance criteria

- [ ] AC1 — Core derivation unit tests exist and pass: a new file `apps/core/internal/server/immediate_create_response_test.go` (same package as the two `buildCreateBookingResponse*` builders it tests — no fixture needed, they are pure assembly) asserts (a) a fresh create's response `booking.created_at` parses to a finite RFC3339 instant, (b) a PENDING response yields `hold_expires_at == created_at + TimerAPendingExpiry` (the imported saga constant), (c) absence on non-PENDING/HELD responses. Bar: `go test ./internal/server/ -run ImmediateCreateResponse -v -count=1` from `apps/core` exits 0 AND `go test ./internal/server/ -run ImmediateCreateResponse -v -count=1 | grep -c '^--- PASS'` prints ≥ 3 (positive assertion — a filter selecting nothing reads 0 PASS lines and fails the bar).
- [ ] AC2 — Gateway forwards the server-issued values: in `apps/gateway`, `src/booking/booking.controller.spec.ts` gains a describe block carrying the literal string `expires_at (hold expiry forwarding)` with cases: immediate response with `hold_expires_at` set → envelope includes `expires_at` verbatim; absent → envelope omits it (no NaN/undefined leak). Bar: `grep -c "expires_at (hold expiry forwarding)" src/booking/booking.controller.spec.ts` prints ≥ 1 AND `bunx jest src/booking -t "hold expiry forwarding" 2>&1 | grep -E '^Tests:\s+[2-9][0-9]* passed'` prints ≥ 1 line (jest's `Tests: N passed, M skipped` summary goes to STDERR, hence the `2>&1`; the exit code alone is vacuous green on zero matches, so the passed count is the assertion).
- [ ] AC3 — Wire + staging hygiene: the gateway's generated ts-proto mirrors the new field in camelCase (`holdExpiresAt` — ts-proto emits camelCase properties; the WIRE name stays `hold_expires_at` via proto-loader), so: `grep -rln "holdExpiresAt" apps/gateway/src/proto/` exits 0 with output (if the patch-local codegen does not produce it, regenerate via the repo's buf flow — in scope per Implementation details); `npx tsc --noEmit -p tsconfig.app.json` in `apps/gateway` exits 0.
- [ ] AC4 — Core static + suite gates: `go build ./...` and `go vet ./...` exit 0 from `apps/core`; scoped `go test ./internal/booking/... -count=1` exits 0.
- [ ] AC5 — Live-contract probe (completion evidence, not a gate): after landing, a consumer booking through the running bench shows the hold countdown instead of the no-timer line; recorded in `## Verification` with the response's `expires_at` value if the bench is up. WAIVED if the bench is unavailable at close (waiver row in `## AC waivers` naming approver).

## Acceptance criteria pass bars are self-contained

Commands above are complete as written from the repo root or the named app directory; no fixture outside the repo is required.

## Verification

Implementer scoped runs (2026-11-04; testing/QA/lead lanes re-run and adjudicate at close):

AC1 (core derivation): `go test ./internal/server/ -run ImmediateCreateResponse -v -count=1` from `apps/core` → exit 0; PASS lines: 4 (`--- PASS` count 4). Tests: FreshCreateStampsCreatedAt (both builders), PendingYieldsTimerAExpiry, HeldYieldsTimerBExpiry, ExcludesExpiryOnNonHoldStatus.

AC2 (gateway forwarding): `grep -c "expires_at (hold expiry forwarding)" src/booking/booking.controller.spec.ts` → 1. `bunx jest src/booking -t "hold expiry forwarding"` → 2 passed, 0 failed; full file suite `bunx jest src/booking/booking.controller.spec.ts` → 12 passed, 12 total. DISCLOSED BAR-FORM MISMATCH: the bar's `grep -E '^Tests:\s+[2-9][0-9]* passed'` exits 1 because jest's filtered summary prints `Tests: 34 skipped, 2 passed, 36 total` (skipped-first ordering never matches the anchor). The cases themselves pass; see decision row 2026-11-04 (bar not edited by the implementer — testing/QA/lead adjudicate).

AC3 (wire + staging hygiene): `grep -rln "holdExpiresAt" apps/gateway/src/proto/` → `src/proto/csprng/booking/v1/booking.ts`, exit 0. `npx tsc --noEmit -p tsconfig.app.json` in `apps/gateway` → exit 0. `npx eslint` on touched paths → 0 errors (pre-existing style warnings only). NOTE: gateway TS stub regenerated in the working tree only (gitignored build artifact per TKT-058); the committed slice is proto source + Go stub + core + gateway controller (decision row 2026-11-04).

AC4 (core static + suite gates): `go build ./...` exit 0, `go vet ./...` exit 0, `gofmt -l` on touched Go files empty, `go test ./internal/booking/... -count=1` → ok (`github.com/csprng/core/internal/booking 0.091s`). Codegen: `buf generate --template buf.gen.yaml --path ../../proto/csprng/booking/v1/booking.proto` (cwd `apps/core`) exit 0; pb.go diff limited to the new field + descriptor bytes. Migration-policy scope review: no model/migration/store touched (decision row 2026-11-04).

Commits (this slice): `4456abf9` proto + Go stub (Gate-Override: one logical contract change), `1d53dcd7` core derivation + tests, `cddb4ba7` gateway forwarding + specs. AC5 live-contract probe: not run (bench not probed by this lane; left for lead close, waivable per ticket).

Testing gate re-runs (backend-testing / frontend-testing, 2026-11-04; bars executed exactly as written, from the named directories; no production code edited):

AC1: `go test ./internal/server/ -run ImmediateCreateResponse -v -count=1` from `apps/core` → exit 0. `--- PASS` count 4 (bar requires ≥ 3). Tests: TestImmediateCreateResponseFreshCreateStampsCreatedAt, TestImmediateCreateResponsePendingYieldsTimerAExpiry, TestImmediateCreateResponseHeldYieldsTimerBExpiry, TestImmediateCreateResponseExcludesExpiryOnNonHoldStatus. Files read: `apps/core/internal/server/immediate_create_response_test.go` (106 lines), `apps/core/internal/server/booking_grpc.go` lines 465-519 (shared assembler `buildCreateBookingResponseWith` + `holdExpiryPtr`).

AC2: `grep -c "expires_at (hold expiry forwarding)" src/booking/booking.controller.spec.ts` from `apps/gateway` → 1, grep exit 0. `bunx jest src/booking -t "hold expiry forwarding"` → jest exit 0, summary line verbatim: `Tests:       34 skipped, 2 passed, 36 total` (2 passed, 0 failed). The pinned bar `bunx jest src/booking -t "hold expiry forwarding" 2>&1 | grep -E '^Tests:\s+[2-9][0-9]* passed'` → no output, pipe exit 1. Two separate facts: the cases pass; the bar form never matches jest's skipped-first summary. File read: `apps/gateway/src/booking/booking.controller.ts` lines 210-259 (conditional `expires_at` add at line 244-246).

AC3: `grep -rln "holdExpiresAt" apps/gateway/src/proto/` from repo root → `apps/gateway/src/proto/csprng/booking/v1/booking.ts`, grep exit 0. `npx tsc --noEmit -p tsconfig.app.json` in `apps/gateway` → exit 0 (only an npm package-manager config warning on stderr). Working-tree-only caveat: `git ls-files apps/gateway/src/proto/` lists exactly two tracked legacy files (availability.ts, booking.ts, last committed f840ea19); `apps/gateway/.gitignore` line 3 ignores `src/proto/` (TKT-058); `git diff --stat` shows the regenerated booking.ts as an uncommitted working-tree modification (88 insertions, 93 deletions) carrying `holdExpiresAt?: string | undefined;` at line 235. The committed slice contains no TS stub, so AC3 passes only on this working tree; a fresh clone needs `npm run proto:generate` first.

AC4: from `apps/core`: `go build ./...` → exit 0, no output. `go vet ./...` → exit 0, no output. `go test ./internal/booking/... -count=1` → exit 0, `ok github.com/csprng/core/internal/booking 0.084s`.

Coverage (go test -coverprofile, scoped packages): `go test ./internal/booking/ -coverprofile` → exit 0, coverage 78.1% of statements (cover -func total 78.0%). `go test ./internal/server/ -coverprofile` → coverage 71.9% of statements but suite exit 1 on four failures in files untouched by this slice: TestStoreWrappedKeysJWTLiveVenueStores, TestStoreWrappedKeysLiveVenue, TestComposedSearchDenialWritesOneDenyPathAuditRecord (CSPRNG_RLS_TEST_DATABASE_URL not set), TestComposedSearchWritesAuditRow (same env cause). Both packages clear the 60% internal/ floor; the server-package red is foreign venue/environment drift, not a TKT-051v regression — named here for QA/lead triage, not absorbed.

Proto field-number check: `proto/csprng/booking/v1/booking.proto` BookingView lines 158-162 read directly: `booking_envelope = 12` (TKT-051q) immediately above `hold_expires_at = 13`. The pinned 12 was taken after the cut; the 2026-11-04 supersession row records this. Deviation legitimate and recorded; this lane reports it, the lead reconciles the pinned text.

Files actually inspected by this lane: the brief, this ticket, `docs/house-rules.md`, `docs/dos-and-donts.md`, `docs/architecture/migration-policy.md`, `proto/csprng/booking/v1/booking.proto` (BookingView block), `apps/core/internal/server/booking_grpc.go` (lines 465-519), `apps/core/internal/server/immediate_create_response_test.go`, `apps/gateway/src/booking/booking.controller.ts` (lines 210-259), `apps/gateway/.gitignore`, plus git log/status/ls-files output for the slice commits. No other file is cited as read.

Testing verdict: AC1 PASS, AC2 bar-form FAIL (cases pass 2/2; bar adjudication for QA/lead), AC3 PASS on working tree only, AC4 PASS. Ticket stays open/in-progress; AC boxes and Status untouched. Fix owners: AC2 bar-form edit → lead/QA lane; fresh-clone AC3 posture (regen wiring) → lead decision; foreign server-package failures → owning lanes of the named tests.

## Files touched (TKT-051v)

To be filed at close with per-file SHAs (proto + codegen artifacts, apps/core derivation, apps/gateway controller).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | backend-testing / frontend-testing | AC1-AC4 bars + coverage (commands and exit codes in Verification) | Tentative testing result: AC1 PASS (exit 0, 4 PASS), AC2 cases pass 2 of 2 but literal bar exits 1 (bar-form mismatch, adjudication for QA/lead), AC3 PASS on working tree only (TS stub uncommitted per TKT-058), AC4 PASS (build/vet/booking exit 0). Coverage booking 78.1 percent, server 71.9 percent. No grade claimed; final Audit/code-review row belongs to the lead. |

## Risks / open questions

- Proto field addition touches a shared message — buf lint/diff on `proto/` should confirm no wire-number conflicts (field 12 unoccupied, verified at cut).
- **Prod-leg replay exposure (accepted this child, see Reach scoping in Implementation details):** a replayed create on the fire-and-forget production route answers a fresh full window from a fresh build stamp, because the synthesized `CreationResult` carries no stamp (booking_grpc.go:143,160-163) and `Reservation` carries no `CreatedAt` (saga.go:953-964). Consistent with TKT-304's stance; closing it needs carrier work (thread a stamp through the dedupe return/builder args) — named follow-up for a later 051-family child, not this child's scope.
- Timer-B (48h HELD) derivation is included for completeness; if HELD is unreachable from the immediate create response in practice, the case is still asserted as vacuously safe.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |
