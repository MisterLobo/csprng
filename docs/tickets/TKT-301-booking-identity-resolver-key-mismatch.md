<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Booking identity resolver keys on the wrong ident column (`WHERE sub` vs the JWT subject = `ident.user_id`)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, booking, database
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: Supervisor (investigated root cause from the runtime error; filed ticket); implementer(s): Supervisor (production change + regression test, per user directive to investigate-and-fix, TKT-300 precedent); testing: backend-testing agent (2026-11-01, scoped QA gate green, commit de804cd2); QA: backend-lead (2026-11-01, code review grade A, commit c9a92341); closer: backend-lead (2026-11-01, close-out, this commit)
- **Created:** 2026-11-01
- **Linked sessions:** `docs/sessions/2026-11-01.md`
- **Related:** [TKT-300](TKT-300-booking-identity-resolver-ambiguous-sub.md) (sibling defect in the same seam — SQLSTATE 42702 already fixed `done`; this ticket is the NEXT defect the fixed query exposed); [TKT-051h](TKT-051h-booking-caller-identity-seam.md) (the identity seam design, still `draft`); [TKT-051g](TKT-051g-core-booking-read-transport.md) (the `GetBooking`/`CreateBooking` transport that calls `ResolveIdentity`)

## Goal

`bookingIdentityResolver.ResolveIdentity` runs at HEAD after TKT-300's fix (query is `SELECT ... FROM ident WHERE sub = ?`) and returns `13 INTERNAL: resolve identity: booking: resolve identity for sub "<uuid>": sql: no rows in result set` for every real consumer caller, because the value it is handed (the JWT `sub`) is the tenant-local `ident.user_id` UUID — never the opaque `ident.sub` login identifier the WHERE clause keys on. After this ticket: the resolver grips `ident.user_id`, the live-venue regression test seeds a row the way production enrollment does (opaque login id + derived user id) and resolves through the production caller shape, and `CreateBooking` resolves the caller identity.

## Background / context

The runtime error (user report, 2026-11-01):

```
Error: 13 INTERNAL: resolve identity: booking: resolve identity for sub "3d47467a-82ab-5d98-803d-273558bf724d": sql: no rows in result set
```

The chain, traced through the tree at HEAD ~`999c85f7`:

1. **Enrollment builds the row with two distinct identifiers.** `prepTenantCeremony` (`apps/core/internal/authz/tenant_invite.go:256-273`) sets `UserID = DeriveTenantUserID(anchorID, ch)` — a deterministic **v5 UUID** over the anchor id + channel scope (SHA-1, `tenant_identity.go:414-423`) — and `LoginID = NewTenantLoginID()` — a **crypto-random opaque base64 value** (`tenant_identity.go:366-372`, "no email, tenant or timestamp structure"). `EnsureIdentity` inserts both: `ident.sub = LoginID`, `ident.user_id = UserID` (`tenant_identity_bun.go:209-213`). The two are never equal.

2. **The mint stamps `sub = ident.UserID` into the JWT.** The C-side tenant-channel path (`MintForAssertion`, `apps/core/internal/authz/signal_envelope.go:292-328`) resolves `TenantIdentityInChannel` and stamps `sub = ident.UserID.String()` (line 317). `DeriveTenancy`'s contract says it in prose too: "the minted token carries the tenant-local identity id as its `sub` (never the anchor row id)". The reported error's sub — `3d47467a-82ab-5d98-803d-273558bf724d` reads as a version-5, RFC-variant UUID (third group starts `5`, fourth starts `8`) — is exactly `DeriveTenantUserID`'s output shape.

3. **The booking handler passes the JWT subject into the resolver.** The JWT tenant interceptor builds `tc.UserID = claims.Subject` (`apps/core/internal/server/jwt_tenant_interceptor.go:309-313`), and `CreateBooking` calls `s.identity.ResolveIdentity(ctx, tc.TenantID, tc.UserID, bRole)` (`apps/core/internal/server/booking_grpc.go:145`).

4. **The resolver queries the wrong column.** `ResolveIdentity` reaches the tenant schema (TKT-300 fixed the `FROM ident, ident` cross-join) and runs `tx.NewSelect().Model(&ti).Where("sub = ?", sub)` (`apps/core/internal/server/booking_wiring.go:67`) — but `sub` here is the tenant-local user UUID, and no `ident.sub` ever equals a user_id. Every consumer call misses → `sql.ErrNoRows` → wrapped as 13 INTERNAL.

**Why the TKT-300 regression test did not catch it:** `booking_wiring_test.go:123` seeds the fixture row and then calls `resolver.ResolveIdentity(ctx, schema, sub, ...)` passing the SEEDED ROW'S OWN `sub` — a value that no production caller can ever hold (production hands it the row's `user_id`). The test proves the query executes, not that production's key matches.

The same key convention already exists in the authz store: `selectTenantIdentByUserSQL` … `WHERE user_id = ?` (`tenant_identity_bun.go:96-100`), used by `LookupIdentityByUserID` — "finds the identity a derived user id already owns". The booking resolver must use the same grip.

## Scope

- In scope:
  - **The WHERE-key fix** in `apps/core/internal/server/booking_wiring.go` (`ResolveIdentity`): query `user_id = ?` instead of `sub = ?`, with the comment updated to state the subject-shape contract (JWT sub on the tenant-channel path = `ident.user_id`).
  - **The regression test** (`booking_wiring_test.go`) updated to seed and call the way production does: opaque `ident.sub` ≠ `user_id`, and the argument passed to `ResolveIdentity` is the seeded `user_id` (v5-shaped UUID), with a negative path asserting a value that matches only `ident.sub` does NOT resolve (fail-closed).
- Out of scope / non-goals:
  - No change to the mint path (`signal_envelope.go`), the JWT interceptor, `tenant_identity_bun.go`, or the enrollment ceremony — the JWT subject shape is correct and TKT-141-honored.
  - No change to the `booking.CallerIdentityResolver` interface, `booking_grpc.go` error mapping (a missing-identity miss stays fail-closed; re-mapping its gRPC code would widen the defect path — recorded as a follow-up instead).
  - No schema change, no migration, no RLS change.
  - The seam design (TKT-051h) is not re-designed; only the lookup key is corrected.

**Interface boundary.** This ticket CONSUMES the `availability.ScopeResolver` seam (injected as `bookingIdentityResolver.scope`, production wiring in `server.go`) and `models.TenantIdent`; it does NOT change either. The subject-shape contract it relies on is owned by the mint path (`signal_envelope.go:317`, TKT-100/TKT-141 verdicts) — this ticket only makes the reader match that contract, never redefines it.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. Provision a tenant, enroll a consumer (enrollment inserts `ident (sub = <opaque>, user_id = <v5 uuid>, record …)`).
2. Authenticate on the tenant channel → Core JWT mints `sub = ident.user_id` (`signal_envelope.go:317`).
3. Call `CreateBooking` → `booking_grpc.go:145` → `booking_wiring.go:67` queries `WHERE sub = <v5 uuid>` → no `ident.sub` holds a UUID → `sql.ErrNoRows`.

**Expected:** ResolveIdentity returns `booking.CallerIdentity{ConsumerID: <user_id>}` (the row keyed by the caller's tenant-local user id).
**Actual:** `Error: 13 INTERNAL: resolve identity: booking: resolve identity for sub "<user-id-uuid>": sql: no rows in result set` — every consumer, every call.
**Reproduces on:** HEAD ≃ `999c85f7` with a live tenant schema (durable cluster 5432); the updated regression test reproduces on the sanctioned scratch venue at 15432.

**The fix** — re-key the lookup onto the column the JWT subject carries, `booking_wiring.go` (`ResolveIdentity`, currently line 67):

```go
// before (buggy): the handler passes the JWT sub = ident.user_id,
// but this grips ident.sub (the opaque login id) → no row ever matches
return tx.NewSelect().Model(&ti).Where("sub = ?", sub).Scan(ctx)

// after (fixed): grip the tenant-local user id the JWT subject IS
return tx.NewSelect().Model(&ti).Where("user_id = ?", sub).Scan(ctx)
```

The production change removes/rewrites that one WHERE line plus its comment, and the regression test is reshaped to mirror the production caller (seed opaque sub + derived user_id; call with the user_id; assert a sub-only match does not resolve). Cause, not symptom: the query now keys on the same column the mint stamps (`user_id` UNIQUE per migration 000025's template), so the subject the caller presents and the key the resolver reads are the same identifier class.

## Implementation details

- `booking_wiring.go` (`ResolveIdentity`): the WHERE clause becomes `Where("user_id = ?", sub)`; the function's doc comment gains the subject-shape contract line: the co-sub (JWT sub on the tenant-channel path) is `ident.user_id` — the tenant-local, per-(human, tenant) UUID the mint stamps — never `ident.sub`, which is the opaque login identifier and is present in the token under no name. Nothing else in the function moves (scope resolution, `SET LOCAL search_path`, role switch stay byte-identical).
- `booking_wiring_test.go` (`TestResolveIdentity_LiveVenue`): the seed keeps `Sub` (opaque, `NewTenantLoginID`-shaped — NOT the user UUID) and `UserID` distinct as they are at enrollment; the call passes `userID` (the production shape); a new negative assertion calls with the seeded opaque `Sub` and expects `sql.ErrNoRows` class failure wrapped by the resolver — a value matching only `ident.sub` must not resolve, keeping the lookup fail-closed against aliasing the two identifiers.
- Route parity: the authz store's `LookupIdentityByUserID` (`tenant_identity_bun.go:96-100,536`) is the precedent for keying `ident` on `user_id`; the booking resolver keeps its raw Bun shape (single-table query behind the same `SET LOCAL search_path` transaction as TKT-300 left it) rather than gaining a second dependency.
- The `sub` parameter name stays (it IS the JWT sub contract; callers of `booking.CallerIdentityResolver` are untouched) — only the column it grips changes, documented at the call site.

## Plan

1. Apply the fix in `booking_wiring.go` (WHERE sub → user_id, comment updated).
2. Reshape `booking_wiring_test.go` to seed like production and add the negative path; run the live-venue test on 15432.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage, `go vet`, `go build`, and have the team lead perform the code review — the change sits in the tenant-identity / PII path, so the full review applies regardless of line count.
4. Doc-integrity gate (owner: devops-qa — the FINAL gate): `node scripts/gate-doc-integrity.mjs` → exit 0 with REGRESSION 0.
5. Lead close-out (owner: team lead): commit SHAs recorded, ACs ticked, Status → done.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-01 | **Root cause: key-class mismatch between the JWT subject and the lookup column.** The handler passes the JWT `sub`, which the C-side mint stamps as `ident.UserID` (`signal_envelope.go:317`), while the resolver grips `ident.sub` — the opaque crypto-random login identifier (`tenant_invite.go:261`, `NewTenantLoginID`). No production row can ever make the WHERE true. | The value in the runtime error (`3d47467a-…-8…`) is a v5 UUID, which is `DeriveTenantUserID`'s exact output shape (SHA-1 v5 over `uuid.NameSpaceOID`, `tenant_identity.go:422`); the subject-stamping prose in `DeriveTenancy` ("the minted token carries the tenant-local identity id as its `sub`") and the code agree. TKT-300's live-venue test masked it by passing the row's own `sub` (a value only a test can synthesize). | Re-keying the MINT so the token sub carries `ident.sub` (REJECTED: that breaks the TKT-141 ruling the subject is the tenant-local identity id, forking every downstream consumer of the claim and every live token); joining through `users` by display name or email (REJECTED: no such stored link, and an email-based read is exactly what ADR-025's unlinkability discipline keeps out of the tenant path). |
| 2026-11-01 | **Grip `user_id` (`WHERE user_id = ?`) rather than any new parameter or field rename.** `ident.user_id` is UNIQUE by construction (migration 000025 template; `selectTenantIdentByUserSQL` exists for exactly this read class, `tenant_identity_bun.go:96-100`), so the v5-UUID JWT subject resolves exactly one row. The parameter keeps its name (`sub` = the JWT sub contract) and the doc comment states the shape. | Smallest change that meets the Goal: one WHERE token, no interface change, no new dependency, and it matches the store's own by-user read precedent — the reader now matches the contract the mint owns, rather than the contract being redressed. | Adding a `CallerIdentityResolver` signature change (REJECTED: contract churn far beyond the defect, and TKT-051h owns that seam's design); resolving via `authz.BunTenantIdentityStore.LookupIdentityByUserID` (REJECTED for this ticket: it needs a `TenantChannel`, which this seam does not hold — the resolver's kid→schema ScopeResolver seam is the one it consumes; introducing a second identity dependency is TKT-051h redesign scope). |
| 2026-11-01 | **Negative path in the regression test: the opaque `ident.sub` must NOT resolve.** The test now asserts a value matching only `ident.sub` fails with the no-rows class, so the two identifier classes stay non-aliasing and any future re-aliasing of the WHERE key is caught as a red test, not a silent behavior change. | The original defect is invisible to a positive-only test on both keys (the seeded sub resolves, so does the user id — a false pass). The negative bar is what pins WHICH key production uses. | Positive-only test on `user_id` (REJECTED: it would stay green even if someone re-keyed to `sub`, since the emitted SQL differs only in a token); fixture seeding `sub = user_id` (REJECTED: that state is unreachable in production and is exactly what let the bug ship — the test must mirror the ceremony, not the optionality). |
| 2026-11-01 | **Missing-identity miss keeps its fail-closed error; gRPC code re-mapping is a follow-up, not this ticket.** An absent `ident` row for a validated token reaches the error path as before (13 INTERNAL via the existing wrap). | Changing `booking_grpc.go`'s status mapping widens the defect path beyond the one-line repair; a NOT_FOUND re-map needs its own product ruling about what the caller may learn. Recorded for TKT-051h/lang owner. | Mapping `sql.ErrNoRows` → `PermissionDenied` here (REJECTED as in-scope: it shifts the caller-visible error surface, which is a contract decision, inside a bugfix lane). |

## Acceptance criteria

- [x] AC1: The booking identity lookup is keyed on `user_id`. Pass bar: `rg -n 'Where\("user_id = \?"' apps/core/internal/server/booking_wiring.go` → EXACTLY ONE match; and `rg -n 'Where\("sub = \?"' apps/core/internal/server/booking_wiring.go` → NO match (exit 1). (2026-11-01 backend-testing: 1 match at booking_wiring.go:76; sub-pattern exit 1.)
- [x] AC2: A regression test exercises the production caller shape — seeded row has opaque `sub` distinct from `user_id`, the call passes the `user_id` UUID, resolution succeeds — and passes against the live 15432 venue. Pass bar: `go test ./internal/server/ -run '^TestResolveIdentity_LiveVenue$' -v -count=1` (from `apps/core`, with `CSPRNG_RLS_TEST_DATABASE_URL` unset — the test carries the venue DSN) → `PASS`, exit 0; before the fix this test FAILS with `sql: no rows in result set`. (2026-11-01 backend-testing: PASS 0.03s, exit 0, live 15432 venue.)
- [x] AC3: The negative path holds: a value matching only the opaque `ident.sub` does NOT resolve. Pass bar: within `TestResolveIdentity_LiveVenue`, the seeded `Sub`-keyed call asserts the no-rows failure and the test still passes; verified by the same AC2 command (the sub-keyed assertion is in the test body) with exit 0. (2026-11-01 backend-testing: same command, exit 0.)
- [x] AC4: No regression in the existing booking test suite. Pass bar: `go test ./internal/server/ -run 'TestBooking|TestCreateBooking|TestResolveIdentity' -v -count=1` → all PASS, exit 0. (2026-11-01 backend-testing: 11/11 PASS, exit 0.)
- [x] AC5: Toolchain green for the touched paths. Pass bar: `go vet ./internal/server/...` → exit 0; `go build ./...` (from `apps/core`) → exit 0. (2026-11-01 backend-testing: vet exit 0; build exit 0.)
- [x] AC6: Doc-integrity gate passes with REGRESSION 0. Pass bar: `node scripts/gate-doc-integrity.mjs --root .` → exit 0. (2026-11-01 devops-qa: `node scripts/gate-doc-integrity.mjs` → exit **0**; `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=282  PLACEHOLDER=1  UNDATED=0`; `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.`)

## AC waivers

<!-- Only for unticked ACs on a `done` ticket. Leave the table out entirely
   when there are no waivers. -->

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
(2026-11-01, HEAD 159c7430)
gofmt -l booking_wiring.go booking_wiring_test.go        → clean (after -w on the test file)
go build ./...                                          → exit 0
go vet ./internal/server/...                            → exit 0
go test ./internal/server/ -run '^TestResolveIdentity_LiveVenue$' -v -count=1
  → PASS (0.03s) live on 15432 — production caller shape resolves
Pre-fix refutation (WHERE back on sub, temp): the same test FAILS —
  "a sub-only value must fail with the fail-closed uuid/no-rows class"—
  the production-shape call misses; restored → PASS. Cause fixed, not symptom.
go test ./internal/server/ -run 'TestBooking|TestCreateBooking|TestResolveIdentity' -count=1
  → ok github.com/csprng/core/internal/server (exit 0)
```

## Files touched (TKT-301)

| File | Change | Commit |
| ---- | ------ | ------ |
| `apps/core/internal/server/booking_wiring.go` | `ResolveIdentity` WHERE re-keyed `sub = ?` → `user_id = ?`; doc comment records the subject-shape contract (JWT sub = `ident.user_id`, TKT-301) | `159c7430` |
| `apps/core/internal/server/booking_wiring_test.go` | `TestResolveIdentity_LiveVenue` reshaped to the production caller: opaque login-id `sub` and `user_id` seeded distinct (as `prepTenantCeremony` builds them), the call passes the `user_id` UUID, and the negative path pins that a sub-only value fails closed (uuid parse / no-rows class) | `159c7430` |
| `docs/tickets/TKT-301-booking-identity-resolver-key-mismatch.md` | NEW — this ticket | `27fa8d5f` |
| `docs/tickets/README.md` | Index row for TKT-301 (status `in-progress` → later each gate) | `27fa8d5f` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-01 | backend-testing agent | QA gate: scoped suite + coverage + AC1 bars | ALL GREEN. AC1: `rg 'Where\("user_id = \?"'` → exactly 1 match (booking_wiring.go:76); `rg 'Where\("sub = \?"'` → no match (exit 1). AC2/AC3: `go test -run '^TestResolveIdentity_LiveVenue$' -v -count=1` → PASS (0.03s), exit 0, live on 15432 (port probed OPEN; no SKIP). AC4: `go test -run 'TestBooking\|TestCreateBooking\|TestResolveIdentity' -v -count=1` → 11/11 PASS, exit 0. AC5: `go vet ./internal/server/...` exit 0; `go build ./...` exit 0 (from apps/core). Coverage (`go test ./internal/server/ -coverprofile`): package total 73.6% (≥60% internal/ gate holds), `ResolveIdentity` 63.6%. Note (environmental, out-of-scope packages' fixture requirement): the FIRST coverage run without `CSPRNG_RLS_TEST_DATABASE_URL` set had 2 FAILs — `TestComposedSearchDenialWritesOneDenyPathAuditRecord` + `TestComposedSearchWritesAuditRow`, both "URL is not set; cannot run" (71.5% partial); re-run with the AGENTS.md-sanctioned 15432 DSN → exit 0, 73.6%. No skip observed in the live-venue test. |
| 2026-11-01 | backend-lead (team lead — QA-stage code review; reviewer is not the implementer, never the dev agent) | Code review (QA stage) — grade A — commit `159c7430` read as a diff; re-run by me at HEAD `de804cd2` | **ACCEPT — grade `A`, the `A` floor holds. REQUESTED: none.** Preconditions all three VERIFIED and re-verified at verdict time (shared tree note: another lane had uncommitted work in the same package — none on the ticket's paths; each landed commit carries `Refs: TKT-301`: `159c7430`, `27fa8d5f`, `75199c00`, `de804cd2`). Per criterion: **A Quality A** — the one-token WHERE change follows the authz store's own precedent `selectTenantIdentByUserSQL` = `WHERE user_id = ?` (`tenant_identity_bun.go:96-100`, verified in tree); the doc-comment subject-shape contract cites `signal_envelope.go:317` and I verified that exact line is `sub = ident.UserID.String()`; error paths explicit and untouched; no dead code; gofmt clean. **B Pragmatic A** — production diff `10+/1−` on `booking_wiring.go` (9 of the 10 added lines are the doc comment, one code line) + `59+/26−` confined to its test file; `git show --name-only 159c7430` → exactly those 2 files; no drive-by, no scope creep. **C Secure A** — fail-closed preserved: a mis-classed/unknown subject reaches no rows → the existing wrapped error (`booking_wiring.go:78-80`); tenant isolation untouched (`SET LOCAL search_path` + `quoteIdentSafe` byte-identical); the re-key does not weaken isolation (single-table read inside the tenant-scoped transaction); the test DSN is the AGENTS.md-published scratch-venue dev credential, not a production secret; no PII path added. **D Production-grade A** — both modes exist and were both exercised: the prod adapter (Bun resolver against real Postgres) on the sanctioned scratch venue 15432 (`PASS 0.04s`, I probed the port, no SKIP — ran it personally), and the no-infra mode behind the `booking.CallerIdentityResolver` seam (fake resolvers in the handler suite, green in the scoped run without a DSN); the resolver is infra-bound by design and production wiring (`server.go`) never swaps an in-memory stand-in, so the fail-closed-against-prod concern does not arise. **E Testability A** — deterministic, negatives covered (sub-only value must NOT resolve, asserted on the uuid-parse/no-rows failure class), assertions on behavior; micro-note (non-finding): the test seeds `uuid.New()` (v4) where production derives a v5 `DeriveTenantUserID` — both are `uuid`-typed column values so the resolution mechanics are identical; the ident-class distinction the test pins (opaque `sub` ≠ `user_id`) is unaffected. **F Goal & Scope A** — every in-scope item delivered (WHERE re-key + contract comment; production-shape test + negative path); no out-of-scope file; no stub; **cause-level verified by MY refutation, executed twice**: temporarily re-keyed the WHERE back to `sub` → the live-venue test FAILS with the exact reported mechanism (`booking: resolve identity for sub "<uuid>": sql: no rows in result set` = the real production failure shape), restored byte-for-byte (`git status` clean on the file) → re-run PASS 0.04s. The fix's mechanism fully explains why the reproduction now passes; NOT a symptom patch. **G Hygiene A** — `go build ./...` exit 0, `go vet ./internal/server/...` exit 0, `gofmt -l` clean; `go tool staticcheck -checks SA1019 ./internal/server/...` → 3 findings, ALL pinned in the TKT-297a baseline (gate script: `TOTALS FINDINGS=3 BASELINE=3 NEW=0`, `VERDICT: PASS`); the `internal/server` finding is `provider_embeddings_writer.go:187` (`bun.In`) — an UNTOUCHED file with a named burn-down trigger in the baseline — recorded follow-up, not this ticket's finding. **Ticket impl-detail quality (house rule): A** — the `## Implementation details` were exact enough that nothing had to be invented (the delivered WHERE text, comment contract, and test shape match them verbatim); the stated scope boundaries were true of the tree at implementation time; ACs and details agree. AC6 (doc-integrity, devops-qa) remains open as the next and FINAL gate. |
| 2026-11-01 | devops-qa agent | **Doc-integrity gate (FINAL, read-only): node scripts/gate-doc-integrity.mjs** | PASS — exit code **0**. Totals line: `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=282  PLACEHOLDER=1  UNDATED=0`. Verdict line: `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` Totals interpretation: REGRESSION=0 → nothing blocking, gate green by construction at the baseline (282 HISTORICAL-DISCLOSED are pre-existing pinned findings — pre-rule `(est.)` stamps, legacy pre-gate stamp shapes/date-section splits, pre-200 Priority-vs-grandfathering rule contradiction — reported class, NEVER blocks, never rewritten); PLACEHOLDER=1 is `docs/sessions/TEMPLATE.md:5` template text, explicitly not a violation; UNDATED=0. Supplementary probe: 4 HEALED baseline pins (L5/C10 TKT-106d/e/f/g) + session-coverage probe clean (3200/3200 committed slices covered, none uncovered). AC6 PASS — the FINAL gate of the QA pipeline is green. |
| 2026-11-01 | backend-lead (team lead — closer) | Close verdict + commits | **CLOSED — Status `done`**. Verified before filing: `git status --short` empty on `apps/core/internal/server/booking_wiring.go`, `booking_wiring_test.go`, and this ticket; `git log --format='%H %s' --grep='Refs: TKT-301'` shows all 7 landing commits; the grade-A review row is present with per-criterion A–G evidence from `backend-lead`; all 6 AC boxes `[x]` with executed evidence; my own spot-run of the AC2/AC3 command (`go test ./internal/server/ -run '^TestResolveIdentity_LiveVenue$' -count=1`, venue 15432) → `ok github.com/csprng/core/internal/server 0.058s`, exit 0. Commit ledger: `159c7430` fix code — WHERE re-keyed `sub = ?` → `user_id = ?` + subject-shape contract comment (`booking_wiring.go`); `27fa8d5f` ticket + index row filed; `75199c00` Status → `qa` + implementer verification evidence; `de804cd2` testing QA-gate row (backend-testing); `c9a92341` code-review grade-A row (backend-lead); `9ad14901` doc-integrity final-gate row (devops-qa, exit 0, REGRESSION 0); `0f5cf966` supervisor implementer session section. This close commit (Status done + index mirror + closer session section) follows. |

## Risks / open questions

- The `GetBooking` read path (`booking_grpc.go:147`) shares this resolver — the fix repairs both write and read transports with one change.
- Missing-identity rows still surface as 13 INTERNAL (fail-closed) — follow-up: re-map the no-rows class to a caller-meaningful code (NOT_FOUND/PERMISSION_DENIED decision belongs to TKT-051h's seam design or its own product ruling).
- If any deployment mints booking-relevant tokens OUTSIDE `MintForAssertion` (bootstrap journeys), verify their subject shape afterward — the change assumes the tenant-channel mint subject = `ident.user_id` everywhere.
