<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-394 — Booking read RPCs 502: ResolveIdentity receives slug where the scope seam wants a UUID

- **Type:** bugfix
- **Priority:** P0
- **Tags:** backend, booking
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); (pending) backend-dev; (pending) QA/closer
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`

<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

## Goal

Fix the live `GET /v1/bookings` 502 (and the same latent bug in GetBooking and the confirm/reject/cancel read paths): three booking read handlers pass the tenant **slug** into `ResolveIdentity`, whose scope seam parses its `kid` as a **UUID** and fails.

## Requirements

- **R1 — UUID at the scope seam (R1).** Every booking read / terminal-transition `ResolveIdentity` call must pass the JWT-derived tenant UUID (`tc.TenantID`) as its first argument; no call site may pass the directory-returned tenant slug, because the consumed `ScopeResolver` parses `kid` with `uuid.Parse`. `Supersedes: none`. Traced by AC1a, AC1b, AC4a.
- **R2 — Slug stays as the schema/RLS scope.** Every `caller.Kid` assignment in the three read handlers must remain `resolution.Slug` byte-identically; the BunStore schema resolver and RLS expect the slug-derived `tenant_<slug>` schema. This ticket does not change that contract. `Supersedes: none`. Traced by AC4b.
- **R3 — Narrow production diff.** The production-code change is confined to the three `ResolveIdentity` first arguments in `apps/core/internal/server/booking_grpc.go`. No gateway, web, proto, or migration/schema change may land in this ticket's own commits. `Supersedes: none`. Traced by AC4a, AC4c.
- **R4 — Hermetic regression proof.** An infra-free test must prove, by positive assertion on the recorded `kid`, that each read / terminal-transition handler hands the tenant UUID to the resolver while still returning its result; a test that only asserts `NoError` is insufficient. `Supersedes: none`. Traced by AC2.
- **R5 — Live proof with honest BLOCKED.** The live `GET /v1/bookings` re-drive must be attempted against the sanctioned local venue with a bearer; venue availability is asserted before use. If venue or bearer is unavailable, record `BLOCKED` with the exact missing path and stop — never fabricate a 200, never improvise a venue, never fall back to the durable cluster. `Supersedes: none`. Traced by AC3.
- **R6 — Clean toolchain and gates.** Build, vet, deprecation, format, doc-integrity and session-stamp gates must be clean for the touched paths and this ticket's lifecycle records. `Supersedes: none`. Traced by AC5.
- **R7 — Commit attribution.** Scope proof is this ticket's own `Refs: TKT-394` commit file list, never the shared worktree (which carries unrelated foreign modifications). `Supersedes: none`. Traced by AC4c.
- **R8 — Gateway structured error log at `refuse()`.** The gateway's `BookingController.refuse()` (`apps/gateway/src/booking/booking.controller.ts:65-70`) must emit exactly one structured error-level log record per masked downstream failure via Nest `Logger`, carrying a machine code, the cause class (R10 closed set) and the `request_id`. The generic allowlisted 502 envelope body stays byte-identical. `Supersedes: none`. Traced by AC6.
- **R9 — Core failure-seam logs.** Core must emit exactly one `authLogWarn` at each booking failure seam: identity/scope failures in `booking_wiring.go` (the `ResolveIdentity` scope wrap at `:65-67`) and the `mapAPIErrorToGRPC` default plus nil/resolve branches in `booking_grpc.go`. Each record carries the cause class (R10 closed set) plus fingerprint/subject attribution (R10). The user's diagnostic `fmt.Println` is not the logging mechanism. `Supersedes: none`. Traced by AC7.
- **R10 — No PII/secret in logs; closed cause-class taxonomy.** No log record may contain a token/bearer, PAN, email or raw SQL error text. Cause classes are a closed set (`identity_not_found`, `scope_uuid_parse_failed`, `tenant_resolve_failed`, `grpc_downstream_unavailable`, `other`); an unclassified cause maps to `other` with no raw prose. The tenant-local UUID subject may be used as audit attribution; whether it is emitted is decided at dispatch and recorded in the Decision log before implementation. `Supersedes: none`. Traced by AC7, AC8.
- **R11 — Envelope/HTTP-code fixtures unchanged.** All existing envelope and HTTP-code fixtures stay byte-identical; this ticket introduces no new denial class and no response-body change. `Supersedes: none`. Traced by AC6, AC8.

## Background / context

The /bookings page (TKT-307b) was the first flow to drive these read handlers with a real bearer, exposing calls that date to TKT-051g/307a/051y (not a TKT-307a regression). The CreateBooking path was always correct: `ResolveIdentity(ctx, tc.TenantID, …)` at `booking_grpc.go:176`. The seam contract is owned by availability (`ScopeResolver`, `server.go:318,327`); its production implementation at `server.go:1233-1241` does `uuid.Parse(tenantID)` then `ResolveTenantByID`. Passing the slug `ggwp` produces `invalid UUID length: 4`, surfacing as `codes.Internal` from the resolver and a gateway 502. The fix keeps the existing ADR/TKT-291 discipline: the row that owns the schema name is identified by its own ID at the seam, while the slug remains the schema/RLS scope.

## Scope

- In scope:
  - The three `ResolveIdentity` first arguments in `apps/core/internal/server/booking_grpc.go` (GetBooking `:279`, ListBookings `:390`, writeCaller `:574` at HEAD `1df9678af`).
  - One hermetic regression fixture asserting the tenant UUID reaches the seam on each read / terminal-transition path.
  - Committing the in-flight backend-dev fix under `Refs: TKT-394` after promotion + dispatch (see Decision log, 2026-11-23 reconciliation row).
  - Structured error logging on the same masked-error path in BOTH core and gateway (user ruling 2026-11-23): one `authLogWarn` at each core booking failure seam (identity/scope in `booking_wiring.go`; `mapAPIErrorToGRPC` default + nil/resolve branches in `booking_grpc.go`) and one structured Nest `Logger` error record at `BookingController.refuse()` in `apps/gateway/src/booking/booking.controller.ts:65-70`. Cause-class taxonomy and PII/secret exclusions per R10. The generic allowlisted envelope body and all HTTP-code/response-body fixtures stay byte-identical (R11).
  - A named log-capture fixture/spy proving one structured record per masked failure and a grep-based fixture proving no raw token/PAN/email/SQL text reaches log output (AC6, AC7).
- Out of scope / non-goals:
  - Changing `caller.Kid = resolution.Slug` at `:292/:400/:579`; changing the `CallerIdentityResolver` or `ScopeResolver` contracts (both are owned elsewhere — this ticket consumes them and changes only the argument value at its own call sites).
  - Gateway/web/proto/migration changes, DB restart, or any change to the availability seam's UUID parse.
  - The user's diagnostic debug print (`fmt.Println("ListBookings:", ident, err)` plus its `fmt` import): when present in the working tree of `apps/core/internal/server/booking_grpc.go` it is foreign/stopped-dev-lane work that is NOT part of this ticket and MUST be EXCLUDED from this ticket's `Refs: TKT-394` commit. Verified at pass 2 (HEAD `ead784c23`): no such print bytes and no `fmt` import appear in the worktree file or its diff, which contains only the three ticket fix hunks; `:392` is a `return nil, status.Error(…)`, not a print. Because another lane may re-add a diagnostic hunk before dispatch, the implementer MUST still use `git add -p` / precise-patch staging and verify no print bytes are staged (see Implementation details). Neither the print nor its absence is depended on by this ticket.

## Reproduction / root cause

**Steps to reproduce**

1. Bring up the local dev stack with the tenant `ggwp` available and a valid bearer exported in the environment.
2. Request `GET http://localhost:3001/api/v1/bookings?page_size=100` with that bearer.
3. Observe the gateway response.

**Expected:** `200` with a bookings array (possibly empty).

**Actual:** `502`; the page shows "Bookings list is not available yet. Please try again later."

**Reproduces on:** local dev stack, 2026-11-23. Historical evidence (provenance: the wrapped-resolver error was observed through the user's diagnostic `fmt.Println("ListBookings:", ident, err)` print — foreign/stopped-dev-lane work, NOT part of this ticket's code and excluded from its `Refs: TKT-394` commit; that print is not required to be present in the tree for the bug to reproduce, and pass 2 verified no such print bytes are present in `booking_grpc.go` at this HEAD): the wrapped resolver error `booking: resolve tenant scope for kid ggwp: resolve tenant by ID: invalid UUID length: 4`.

**Root cause (line numbers are HEAD `1df9678af` actuals):**

- `ResolveIdentity(ctx, resolution.Slug, tc.UserID, role)` at `booking_grpc.go:279` (GetBooking), `:390` (ListBookings), `:574` (writeCaller) — the slug `ggwp` goes to the seam.
- `(*bookingIdentityResolver).ResolveIdentity` at `booking_wiring.go:58` calls `r.scope(ctx, kid)` at `:65` and wraps failure as `booking: resolve tenant scope for kid %s: %w` at `:67` (the exact message above).
- The production seam at `server.go:1233` (`scopeResolver := func…`), `uuid.Parse(tenantID)` at `:1241`, then `ResolveTenantByID`; `uuid.Parse("ggwp")` → `invalid UUID length: 4`. Seam assignment is at `server.go:1820` (`scope: deps.AvailabilityScopeResolver`).
- Contrast: `ResolveIdentity(ctx, tc.TenantID, tc.UserID, bRole)` at `booking_grpc.go:176` (CreateBooking) — correct, and create works.

**The fix** — in `apps/core/internal/server/booking_grpc.go`, change the first argument of `ResolveIdentity` from `resolution.Slug` to `tc.TenantID` at the three read call sites: `GetBooking` (`:279`), `ListBookings` (`:390`), `writeCaller` (`:574`). Keep `caller.Kid = resolution.Slug` at `:292/:400/:579` byte-identical and leave CreateBooking (`:176`) untouched. Also land the hermetic fixture `apps/core/internal/server/booking_grpc_identity_test.go` (`TestBookingReadResolveIdentityTenantUUID`). The production-code change is three one-line argument rewrites; the full QA-stage code review is required regardless of line count because the path is tenant-isolation/RLS-adjacent and touches the tenant-scope seam.

## Implementation details

- `ResolveIdentity(ctx, resolution.Slug, tc.UserID, role)` → `ResolveIdentity(ctx, tc.TenantID, tc.UserID, role)` at `booking_grpc.go:279` (GetBooking), `:390` (ListBookings), `:574` (writeCaller). `tc.TenantID` is already available in all three handlers (each parses it for `ResolveTenantByID`), so it is the row's own ID — no new plumbing. `resolution.ID.String()` would be equivalent; `tc.TenantID` is preferred for consistency with CreateBooking at `:176`.
- Keep `Kid:           resolution.Slug` at `booking_grpc.go:292` (GetBooking), `:400` (ListBookings), `:579` (writeCaller) byte-identical. Note the source uses aligned spacing, so the check is the whitespace-tolerant `grep -cE 'Kid:[[:space:]]+resolution\.Slug'`, not a single-space literal.
- Fixture: `apps/core/internal/server/booking_grpc_identity_test.go` — `TestBookingReadResolveIdentityTenantUUID` with three subtests (ListBookings, GetBooking, ConfirmBooking write path). It uses a `CallerIdentityResolver` fake that records every `kid`, with a directory double returning the deliberately non-UUID slug `ggwp`. Each subtest positively asserts `require.Equal(t, []string{testTenantUUID}, ident.kids, …)` and separately asserts the RPC still returns its list/view. Negative slug behavior is already covered by the real seam's `uuid.Parse`.
- Interface boundary: this ticket consumes `booking.CallerIdentityResolver` (port owned by booking) and `availability.ScopeResolver` (owned by availability); it changes only the argument value at its own three call sites and adds a recording fake. It does not edit either interface, the wiring at `booking_wiring.go:58,65-67`, or the seam at `server.go:1233-1241`.
- Commit discipline: stage only the ticket's own paths with explicit pathspec. Because this shared tree carries foreign/stopped-dev-lane modifications, the implementer MUST use `git add -p` (or an equivalent precise patch such as `git apply --cached` built from HEAD plus only the three intended hunks) against `booking_grpc.go` — NOT a blanket `git add`/`git add -A`. In particular, any foreign diagnostic `fmt.Println("ListBookings:", ident, err)` hunk plus its `fmt` import, if present in the working tree, MUST be EXCLUDED from the `Refs: TKT-394` commit. After staging, verify `git diff --cached` contains NO `fmt.Println` / `ListBookings:` bytes and only the three `ResolveIdentity(ctx, tc.TenantID, …)` rewrites. Do not stage, revert, or otherwise touch the other 42+ unrelated working-tree modifications.
- Structured logging (user ruling 2026-11-23, R8–R11): the user had to inject `fmt.Println` into core to see causes such as `resolve tenant scope for kid ggwp: ...` and `resolve identity for sub "c52ba821...": sql: no rows in result set`. That `fmt.Println` is a TEMPORARY diagnostic this structured logging replaces; it remains a foreign, unstaged hunk in the working tree of `booking_grpc.go` and MUST NOT be touched or staged as part of this ticket's eventual commit (the print-premise clauses above and in Scope are unchanged by this fold).
- Cause-class taxonomy (closed set, R10): classify each masked failure into a fixed enum — at minimum `identity_not_found`, `scope_uuid_parse_failed`, `tenant_resolve_failed`, `grpc_downstream_unavailable`, `other`. Anything not positively classified maps to `other` with NO raw error prose. The tenant-local UUID subject may be used as audit attribution; the dispatch decision (emit or omit) is recorded in the Decision log before coding.
- Gateway seam: `apps/gateway/src/booking/booking.controller.ts:65-70` (`refuse()`) — emit one `logger.error(...)` per masked downstream failure with `{ code, cause_class, request_id }` via Nest `Logger`; keep the allowlisted envelope body byte-identical (R8, R11, AC6).
- Core seams: one `authLogWarn` at each failure seam — `booking_wiring.go:65-67` (identity/scope wrap) and `booking_grpc.go` `mapAPIErrorToGRPC` default plus nil/resolve branches — with `{ cause_class, fingerprint }` and the R10 exclusions (R9, AC7).
- Fixtures: a named log spy asserts exactly one structured record per masked failure at the gateway seam and one `authLogWarn` per core seam; a grep-based fixture asserts no raw token/bearer/PAN/email/SQL text in captured log output (AC6, AC7).
- Reconciliation note (for the pass-2 re-review): this text-only fold leaves AC1–AC5 (including AC4c's "zero paths under `apps/gateway/`" assertion) and R3 ("No gateway … change may land in this ticket's own commits") untouched per the append-only directive, yet R8 requires a gateway logging change under `Refs: TKT-394`. The two read-only lanes MUST reconcile R3/AC4c with R8/AC6 before promotion; this fold does not alter those clauses.

## Prerequisites

- **What infra:** the local dev stack serving the gateway at `http://localhost:3001` and its core gRPC backend, plus a valid bearer for tenant `ggwp` and that tenant's existence. The backend-dev sandbox Postgres (scratch venue) is `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` — port **15432**, never the durable 5432 cluster; it is only needed if a DB-backed re-check is chosen and is disposable.
- **How to reach:** local Tilt/dev stack; assert availability first (see AC3 probe). Export the bearer in the environment (`CSPRNG_BOOKINGS_BEARER`) — never inline it into a command, a ticket, or a log.
- **Who provisions:** whoever owns the local dev stack for the session (backend-dev lane); this ticket does not provision venues inline.
- **STOP LINE:** if the gateway is unreachable, the bearer is absent, or the tenant is missing, record the exact missing path and `BLOCKED` in `## Verification`, stop AC3, and continue with the hermetic ACs. Never improvise access, never point at 5432, never fabricate a 200.

## Plan

1. Promotion gate first: two read-only pre-flight lanes execute every AC bar and return ACCEPT at one HEAD; this document-only pass is not authorization to implement. Dispatch of the build remains the user's explicit ruling at that HEAD.
2. Reconcile the in-flight dev slice (owner: backend-dev): the three uncommitted `ResolveIdentity(ctx, tc.TenantID, …)` hunks in `booking_grpc.go` and the untracked `apps/core/internal/server/booking_grpc_identity_test.go` are PRE-EXISTING work of the stopped dev lane, with ZERO `Refs: TKT-394` commits. They are adopted and committed under `Refs: TKT-394` only after promotion + dispatch — never by this pre-flight gate (see Decision log, 2026-11-23).
3. Implementer: confirm the three one-line argument rewrites and the fixture, then commit atomically under `Refs: TKT-394` with explicit pathspec; verify the staged diff contains no foreign hunks and no diagnostic-print bytes.
4. Testing agent: run the hermetic AC2 suite with coverage (`cd apps/core && go test ./internal/server -coverprofile=coverage.out -run '^TestBookingReadResolveIdentityTenantUUID$' -count=1 -v`, then `go tool cover -func=coverage.out`). QA: run the AC5 static gates.
5. Live re-drive (owner: backend-dev, after step 3 lands): assert venue availability, run AC3 with the env bearer, record redacted output or an honest `BLOCKED`.
5a. Implement structured logging (R8–R11; owner: backend-dev for the core seams, gateway-capable lane for `apps/gateway/src/booking/booking.controller.ts`): add one `authLogWarn` at each core booking failure seam and one structured Nest `Logger` error record at `refuse()`, with the R10 closed cause-class taxonomy and PII/secret exclusions; record the tenant-UUID-attribution dispatch decision in the Decision log before coding. Add the AC6/AC7 log fixtures. Commit under `Refs: TKT-394` with explicit pathspec; the user's diagnostic `fmt.Println` hunk stays foreign/unstaged and is excluded. Note: R3/AC4c's "no gateway paths" assertions predate this fold and must be reconciled by the pass-2 re-review before this step can land a gateway change.
6. Team lead: perform the QA-stage code review on the committed slice (seven criteria, `A` floor, never the implementer) and file the per-criterion findings and grade in `## Audit`.
7. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage, run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning |
|---|---|---|
| 2026-11-23 | Cut as a narrow bugfix, not a reopen of closed TKT-307a | The bug spans three read handlers owned across 051g/307a/051y; a new ticket keeps the fixed call sites reviewable and leaves closed tickets intact. |
| 2026-11-23 | Reconcile the in-flight dev slice as STOPPED, pre-existing, uncommitted work (`Refs:` count = ZERO) | At HEAD `1df9678af` the three `ResolveIdentity(ctx, tc.TenantID, …)` hunks in `booking_grpc.go` are unstaged and `apps/core/internal/server/booking_grpc_identity_test.go` (`TestBookingReadResolveIdentityTenantUUID`) is untracked; `git log --grep='Refs: TKT-394'` returns nothing. Implementation was prematurely started before pre-flight and is stopped. Owner: backend-dev. These files will be committed under `Refs: TKT-394` after promotion + dispatch, not by this gate. This document-only pass touched neither the hunks nor the test. Alternatives rejected: folding them into this pre-flight commit (would launder unpromoted implementation and stage another lane's work), reverting them (destroys another lane's work), or ignoring them (leaves scope ambiguity). |
| 2026-11-23 | Land the merged pass-1 pre-flight fix set as TEXT ONLY | Ground truth re-verified at HEAD: the user's diagnostic debug prints are ABSENT (removed by a concurrent lane), so every premise that they are uncommitted foreign hunks and every `git add -p` instruction built on it was deleted; all line cites were re-keyed to HEAD actuals (`:279/:390/:574`, `:176`, `Kid` at `:292/:400/:579`, `server.go:1241/1820`, `booking_wiring.go:58,65-67`); ACs were made single-outcome with exact commands, expected counts/output and R-ID citations; missing lifecycle sections (Requirements, Background, Prerequisites, Plan, Verification, Files touched) were added. Alternatives rejected: a partial fix (premise and cite drift would still fail pass-2), a status flip or AC ticks (no dispatch, no QA), and committing code (pre-flight is read-only on the build). Note: the deprecation gate is `bash scripts/gate-go-deprecated.sh` at repo root, not under `apps/core` — AC5 names the working path. |
| 2026-11-23 | Pass-2 LIFECYCLE fix: commit the orphan README index row and correct the diagnostic-print premise (append-only; prior rows byte-identical) | Two verified defects at HEAD `ead784c23`. (1) INDEX ORPHAN: the TKT-394 README row existed only in the working tree (`docs/tickets/README.md:711`) and was absent at HEAD (`git show HEAD:docs/tickets/README.md \| grep -c TKT-394` = 0), an `L2` orphan. Fixed by staging that single hunk with explicit pathspec (`git add -- docs/tickets/README.md`), verifying `git diff --cached` contained ONLY the TKT-394 row and zero code/print bytes, and committing under `Refs: TKT-394`; `git show HEAD:docs/tickets/README.md \| grep -c TKT-394` = 1 after. (2) PRINT PREMISE: the pass-1 text asserted the diagnostic print was unconditionally ABSENT and forbade `git add -p`; the Supervisor's pass-2 brief reported a `fmt.Println("ListBookings:", ident, err)` + `fmt` import present in `booking_grpc.go` at `:392`/`:7`. Re-verification at this pass found NO such print bytes and NO `fmt` import in that file (worktree or HEAD): `git diff -- apps/core/internal/server/booking_grpc.go` contains ONLY the three `ResolveIdentity` slug→`tc.TenantID` hunks, line 392 is `return nil, status.Error(…)`, and the file mtime (2026-11-23 20:29:06 +0800) postdates the pass-1 commit (20:21:24), so the tree changed after that pass. To stay TRUE in either state, the print clauses now (a) treat any diagnostic `fmt.Println` / `fmt` hunk as foreign/stopped-dev-lane work that MUST be excluded from the `Refs: TKT-394` commit, (b) MANDATE `git add -p` / precise-patch staging, and (c) keep an achievable `git diff --cached` no-print-bytes guard — rather than falsely asserting the print is unconditionally present or absent. No premise that `git add -p` is unnecessary remains. Supersedes the print premise in the 2026-11-23 pass-1 row above, which is retained byte-identically per append-only. Alternatives rejected: writing the literal "a print IS present" (false of this tree and would fail pass-3 re-review), leaving the ABSENT/`no git add -p` text (same defect as pass 1), and touching code or ACs (this pass is text-only). No code, no AC ticks, no `Status` flip — `Status` remains `draft`; a fresh dual-lane pass-3 re-review is owed before promotion. |
| 2026-11-23 | Fold the user's structured-logging ruling into TKT-394 (R8–R11, AC6–AC8); "Core + gateway both" | Verbatim user ruling (2026-11-23): "add proper logs so errors are not masked" → "Core + gateway both". The gateway's `BookingController.refuse()` (`apps/gateway/src/booking/booking.controller.ts:65-70`) maps a raw downstream error to a generic allowlisted 502 and discards the cause; core `booking_grpc.go` had no `authLogWarn` at its failure seams, forcing the user to inject `fmt.Println` into core to see causes such as `resolve tenant scope for kid ggwp: ...` and `resolve identity for sub "c52ba821...": sql: no rows in result set`. A separate ticket (TKT-395) was cut for this work, then fully removed (file deleted, index row removed, nothing staged) per the user's explicit "DO NOT OPEN NEW TICKET JUST FOR THE LOGS!!! USE 394" ruling. Logging belongs IN TKT-394 because it is the SAME masked-error path: the 502 the bugfix fixes is the one whose cause the gateway discards and the core seams fail to record, so separating them would split one causal chain across two tickets and lose the shared envelope invariant. Reasoning: one structured error record per masked failure (gateway Nest `Logger` with machine code + cause class + `request_id`; core `authLogWarn` at each seam with cause class + fingerprint) preserves diagnosability without changing the client-visible envelope; a closed cause-class set with unknown mapped to `other`, plus R10's PII/secret exclusions, keeps logs non-oracle and non-leaking; the temporary `fmt.Println` is replaced, not retained. Rejected alternatives: (a) a separate ticket — explicitly forbidden by the user and would sever the shared masked-error path; (b) keep the `fmt.Println` diagnostic — unstructured, leaks raw error prose/PII, and is foreign unstaged work that must never be committed here; (c) leak raw downstream bodies or raw error text into logs — violates R10, the allowlist's non-oracle contract and the no-secrets-in-logs hard rule. This is a TEXT-ONLY fold: no code, no AC ticks, no `Status` flip (`draft` stays), no push; the pre-flight re-review cycle is at pass-2 fix stage and both lanes must re-review at the new HEAD before promotion. Append-only: all prior rows byte-identical. |

## Acceptance criteria

- [ ] **AC1a — No `ResolveIdentity` call site passes the slug (R1).** Pass bar: `grep -c 'ResolveIdentity(ctx, resolution.Slug' apps/core/internal/server/booking_grpc.go` → prints `0`. `grep -c` exits 1 on a zero count: the bar is the printed count, not the exit code. Any nonzero count fails.
- [ ] **AC1b — Four `ResolveIdentity` call sites pass `tc.TenantID` (R1).** Pass bar: `grep -c 'ResolveIdentity(ctx, tc.TenantID' apps/core/internal/server/booking_grpc.go` → prints `4` and exits 0 (CreateBooking `:176` plus the three fixed read sites `:279`, `:390`, `:574`).
- [ ] **AC2 — Hermetic regression test passes with three positive kid assertions (R4).** Pass bar: `cd apps/core && go test ./internal/server -run '^TestBookingReadResolveIdentityTenantUUID$' -count=1 -v` → exactly three `--- PASS: TestBookingReadResolveIdentityTenantUUID/...` subtests (ListBookings, GetBooking, ConfirmBooking write path) followed by `ok`. Guard: `apps/core/internal/server/booking_grpc_identity_test.go` must assert `require.Equal(t, []string{testTenantUUID}, ident.kids, …)` in each subtest — a test that only checks `require.NoError` does not satisfy this AC.
- [ ] **AC3 — Live bookings re-drive returns 200 (R5).** Pass bar: first probe `curl -sS -o /dev/null -w '%{http_code}\n' 'http://localhost:3001/api/v1/bookings?page_size=1'` (401/403 = venue up; connection refused = down). If up, run `curl -sS -o tmp/tkt394-bookings.json -w '%{http_code}\n' -H "Authorization: Bearer ${CSPRNG_BOOKINGS_BEARER:?set in env, never inline}" 'http://localhost:3001/api/v1/bookings?page_size=100'` → prints `200`; paste a redacted body excerpt and the status into `## Verification` (no bearer or token bytes). If down/unauthenticated, record `BLOCKED` with the exact missing path per `## Prerequisites` — do not fabricate a 200.
- [ ] **AC4a — The staged fix has zero slug and four tenantID arguments (R1, R3).** Pass bar: `git show :apps/core/internal/server/booking_grpc.go | grep -c 'ResolveIdentity(ctx, resolution.Slug'` → prints `0` (read the count; grep exits 1 on zero); `git show :apps/core/internal/server/booking_grpc.go | grep -c 'ResolveIdentity(ctx, tc.TenantID'` → prints `4`. This reads this ticket's staged/committed file content, not the shared worktree.
- [ ] **AC4b — The three schema-scope kid assignments are unchanged (R2).** Pass bar: `grep -cE 'Kid:[[:space:]]+resolution\.Slug' apps/core/internal/server/booking_grpc.go` → prints `3`. Whitespace-tolerant because the source is aligned; no line-number claims. A single-space literal `Kid: resolution.Slug` grep returns 0 and is not the bar.
- [ ] **AC4c — No gateway/web/proto/schema change in this ticket's own commits (R3, R7).** Pass bar: `git log --format='%H' --grep='Refs: TKT-394' | while read s; do git show --pretty=format: --name-only "$s"; done | sort -u` → every path is under `apps/core/internal/server/` (plus this ticket's own docs); zero paths under `apps/gateway/`, `apps/web/`, `apps/web-e2e/`, any `*.proto`, or `apps/core/migrations/`. The shared worktree's 42+ foreign modifications are not the bar.
- [ ] **AC5 — Toolchain and gates are clean (R6).** Pass bar, in order: `cd apps/core && go build ./... && go vet ./... && gofmt -l internal/server/booking_grpc.go` → exit 0, `gofmt -l` prints nothing; from repo root `bash scripts/gate-go-deprecated.sh` → exit 0; from repo root `node scripts/gate-doc-integrity.mjs` → exit 0 with `REGRESSION=0` (HISTORICAL-DISCLOSED reported, never rewritten); `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs` → exit 0 each; at commit time `node scripts/gate-ticket-required-sections.mjs --staged`, `node scripts/gate-ticket-scope-clarity.mjs --staged` and `node scripts/gate-ticket-uniqueness.mjs` → pass. (No vague "ADR gates" or "devfake"; these are the exact named instruments.)
- [ ] **AC6 — Gateway `refuse()` emits one structured error log per masked failure; body unchanged (R8, R11).** Pass bar: named log-spy fixture in `apps/gateway/src/booking/booking.controller.spec.ts` (test name `TKT-394 refuse logs one structured error record`) via `cd apps/gateway && bunx nx test gateway --testPathPattern=booking.controller.spec.ts --testNamePattern='TKT-394 refuse logs one structured error record' --runInBand --skip-nx-cache` → exactly one `--- PASS` and the spy captured exactly one error-level record whose payload carries `code`, `cause_class` (a member of the R10 closed set) and `request_id`; then `git diff --exit-code -- apps/gateway/src/booking/booking.error-allowlist.spec.ts apps/gateway/src/booking/booking.controller.read.spec.ts` → exit 0 (envelope/HTTP-code fixtures byte-identical).
- [ ] **AC7 — Core emits one authLogWarn per seam with cause class + fingerprint; no PII in logs (R9, R10).** Pass bar: named fixture `apps/core/internal/server/booking_log_identity_test.go` (`TestBookingFailureSeamLogHygiene`) via `cd apps/core && go test ./internal/server -run '^TestBookingFailureSeamLogHygiene$' -count=1 -v` → exactly one recorded `authLogWarn` per seam (identity/scope in `booking_wiring.go`, `mapAPIErrorToGRPC` default + nil/resolve in `booking_grpc.go`), each carrying `cause_class` in the closed set and a `fingerprint`; then grep captured log output `grep -cEi 'bearer|authorization:|[0-9]{13,19}|[[:alnum:]_.+-]+@[[:alnum:]-]+\.[[:alnum:].-]+|sql:|SELECT[[:space:]]' tmp/tkt394-core-logs.out` → prints `0`. The diagnostic `fmt.Println` is neither the mechanism nor staged.
- [ ] **AC8 — Cause-class taxonomy is closed; unknown maps to `other`; envelope fixtures unchanged (R10, R11).** Pass bar: the taxonomy negative fixture asserts an unrecognized raw downstream error yields `cause_class` `other` with no raw prose, and `grep -oE 'cause_class=[a-z_]+' tmp/tkt394-core-logs.out tmp/tkt394-gateway-logs.out | sed 's/.*=//' | sort -u` → prints only members of the closed set {`identity_not_found`, `scope_uuid_parse_failed`, `tenant_resolve_failed`, `grpc_downstream_unavailable`, `other`}; and `git diff --exit-code -- apps/gateway/src/booking/booking.error-allowlist.spec.ts` → exit 0 (no denial-class or response-body change).

## Verification

### Document-gate evidence — pass-1 fix set (2026-11-23, TEXT ONLY)

```
node scripts/gate-doc-integrity.mjs                     → exit 0; REGRESSION=0
node scripts/gate-ticket-required-sections.mjs --staged → PASS
node scripts/gate-ticket-scope-clarity.mjs --staged     → PASS
node scripts/gate-session-stamp-order.mjs               → PASS
node scripts/gate-session-stamp-future.mjs              → PASS
```

### Document-gate evidence — pass-2 LIFECYCLE fix (2026-11-23, ticket-doc + README index only)

```
README orphan at HEAD ead784c2: git show HEAD:docs/tickets/README.md | grep -c TKT-394 → 0
README row landed:       git show HEAD:docs/tickets/README.md | grep -c TKT-394 → 1  (commit a544fa1e, Refs: TKT-394)
README staged proof:     git diff --cached contained ONLY the TKT-394 row; 0 code/print bytes

node scripts/gate-doc-integrity.mjs --quiet                  → exit 0; REGRESSION=0
node scripts/gate-ticket-required-sections.mjs --staged      → PASS (TKT-394; corpus green once a foreign
                                                               incomplete ticket briefly staged by another lane was withdrawn)
node scripts/gate-ticket-scope-clarity.mjs --staged          → PASS
node scripts/gate-session-stamp-order.mjs                    → PASS (0 violations)
node scripts/gate-session-stamp-future.mjs                   → PASS (AHEAD=0)
```

This pass staged only `docs/tickets/README.md` (commit `a544fa1e`) and this ticket file; no code path,
no `fmt.Println`/`ListBookings:` code bytes, no AC tick, no `Status` flip. `Status` remains `draft`.

### Build/test evidence — owed by the implementer at QA (not run by this text-only pass)

```
<AC1a / AC1b counts, AC2 named test output, AC3 redacted status/body or BLOCKED,
 AC4a staged counts, AC4b kid count, AC4c commit file list, AC5 gate outputs>
```

This pass ran no Go build, no test suite, and no service; it did not stage or commit any code, tick any AC, flip `Status`, or touch the in-flight hunks/untracked test.

## Audit

| Date | Owner | Gate / commit | Result |
| ---- | ----- | ------------- | ------ |
| 2026-11-23 | project-manager (author/cutter) | Cut | Draft cut; no QA yet. |
| 2026-11-23 | project-manager (PM doc pass) | Draft pre-flight pass-1 merged fix set — TEXT ONLY; ticket file only, no code commit | Ticket text rewritten and gates green; three uncommitted fix hunks + untracked test acknowledged as the stopped backend-dev lane's work (owner backend-dev, ZERO `Refs:` commits), to be committed after promotion + dispatch — not by this gate. No code staged; `Status` remains `draft`; fresh dual-lane pass-2 re-review owed. |

## Files touched (TKT-394)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-394-booking-read-identity-tenant-uuid.md | 2026-11-23 | doc-only pass-1 pre-flight text pass (no code commit) |
| apps/core/internal/server/booking_grpc.go | 2026-11-23 | NOT committed by this pass — pre-existing stopped-dev-lane hunks, to land under `Refs: TKT-394` after promotion + dispatch |
| apps/core/internal/server/booking_grpc_identity_test.go | 2026-11-23 | NOT committed by this pass — pre-existing untracked stopped-dev-lane test, to land under `Refs: TKT-394` after promotion + dispatch |

## Risks / open questions

- The running core binary may need a rebuild before a live re-drive reflects the fix (binary predates some same-day commits).
- Provider/independent callers still fail closed at `bookingIdentityResolver` for RoleProvider (TKT-070 Phase 2 owns that mapping) — separate, unrelated to the slug/UUID bug.
- The in-flight dev slice is stopped but uncommitted in the shared tree; a concurrent lane's commit could sweep it before dispatch. Re-verify its state at pass-2 and at dispatch; do not revert it.
- `Status` remains `draft`: a fresh dual-lane pass-2 re-review at one HEAD is owed before promotion, and no AC is ticked.
