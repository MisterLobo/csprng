<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-397 — Booking read errors with status 401/409 fall through mapAPIErrorToGRPC to "other"/Unavailable

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, booking
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) implementer; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`

## Goal

Every `booking.APIError` status defined in the domain maps to the correct gRPC code in `mapAPIErrorToGRPC`, so legitimate 401/409 read errors no longer fall into the closed `other` class and surface as `codes.Unavailable`. The domain `Message` is preserved in every gRPC status and all other status mappings stay byte-identical.

## Requirements

- **R1 — 401 maps to Unauthenticated.** `booking.StatusUnauthorized` (401) MUST map to `codes.Unauthenticated`. `Supersedes: none`. Traced by AC1.
- **R2 — 409 maps to Aborted.** `booking.StatusConflict` (409) MUST map to `codes.Aborted`, chosen for state-conflict semantics. `Supersedes: none`. Traced by AC1.
- **R3 — Closed status set fully mapped.** Every status constant defined in `apps/core/internal/booking/errors.go` MUST appear as a `case booking.Status…:` in `mapAPIErrorToGRPC`; no defined status may fall through. `Supersedes: none`. Traced by AC2.
- **R4 — Existing mappings unchanged.** 403→`codes.PermissionDenied`, 404→`codes.NotFound`, 422→`codes.FailedPrecondition`, 500→`codes.Internal` MUST remain byte-identical. `Supersedes: none`. Traced by AC1.
- **R5 — Default closed class survives.** The `default` branch of `mapAPIErrorToGRPC` MUST keep logging `logBookingFailure("booking.mapAPIErrorToGRPC", bookingCauseOther, "")` and returning `codes.Unavailable` for genuinely unknown statuses; the closed cause-class taxonomy from [TKT-394](TKT-394-booking-read-identity-tenant-uuid.md) stays intact. `Supersedes: none`. Traced by AC2, AC5.
- **R6 — Domain Message preserved; no new prose.** Each `status.Error(...)` MUST carry `apiErr.Message` unchanged; no new user-facing or log prose may be invented. `Supersedes: none`. Traced by AC1, AC5.
- **R7 — Narrow fix.** Only `mapAPIErrorToGRPC` cases plus a hermetic Go test may change; domain error constructors, booking business logic, the gateway and the TKT-396 identity fix are untouched. `Supersedes: none`. Traced by AC4.
- **R8 — No PII/raw prose in logs.** No new log record may contain raw error prose, a token, a bearer or an email; the default branch continues to pass the empty subject by design. `Supersedes: none`. Traced by AC5.
- **R9 — No schema change.** This ticket touches no `apps/core/internal/models/` or `apps/core/migrations/` path and emits no DDL; [migration policy §0](../architecture/migration-policy.md#0-scope) is out of scope. `Supersedes: none`. Traced by AC4.
- **R10 — Clean toolchain and gates.** Build, vet, format, deprecation, doc-integrity and session-stamp gates must be clean for the touched paths and this ticket's lifecycle records. `Supersedes: none`. Traced by AC3.

## Background / context

`apps/core/internal/server/booking_grpc.go:514-533` `mapAPIErrorToGRPC` handles only four statuses: `StatusNotFound`→`codes.NotFound` (`:519-520`), `StatusForbidden`→`codes.PermissionDenied` (`:521-522`), `StatusUnprocessable`→`codes.FailedPrecondition` (`:523-524`) and `StatusInternal`→`codes.Internal` (`:525-526`). Its `default` branch (`:527-532`) logs `logBookingFailure("booking.mapAPIErrorToGRPC", bookingCauseOther, "")` and returns `status.Error(codes.Unavailable, apiErr.Message)`.

`apps/core/internal/booking/errors.go:103-110` also defines `StatusUnauthorized = 401` and `StatusConflict = 409`, alongside the four mapped values. `StatusUnauthorized` is emitted by `deny401()` (`errors.go:121`), reachable from `authz.go:164-167/219`; `StatusConflict` is emitted at `payment.go:409` and `service.go:549/981/1152/1166`. Both therefore land in the default branch and are reported as `other` / `codes.Unavailable`.

Live evidence (2026-11-23): `booking failure {"rpc":"booking.mapAPIErrorToGRPC","cause_class":"other","fingerprint":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"}`. The fingerprint is the empty-string hash because `""` is deliberately passed as the subject in the default branch — that is by design, not a defect to fix here. This is the consumer caller's failure after [TKT-394](TKT-394-booking-read-identity-tenant-uuid.md) made its identity resolve (consumer `4f599096…` **is** in `tenant_ggwp.ident`). [TKT-396](TKT-396-auto-release-enrollment-user-id.md) owns the separate provider identity issue.

The default `other` branch and the closed cause-class taxonomy are owned by TKT-394 and remain for genuinely unknown statuses; this ticket only adds the two defined-but-unmapped cases.

## Scope

- In scope:
  - Two new cases in `mapAPIErrorToGRPC` at `apps/core/internal/server/booking_grpc.go`: 401→`codes.Unauthenticated`, 409→`codes.Aborted`, each carrying `apiErr.Message`.
  - One hermetic Go test `TestMapAPIErrorToGRPCStatusCoverage` in `apps/core/internal/server/` covering all six defined statuses plus message preservation.
- Out of scope / non-goals:
  - Domain error constructors (`apps/core/internal/booking/errors.go`, `deny401()`, the `Status*` constants), booking business logic, `authz.go`, `payment.go`, `service.go`, and the gateway: none are edited.
  - The TKT-396 identity ceremony fix and the TKT-394 `ResolveIdentity` fix: untouched.
  - Schema, models, migrations and tenant DDL: per [migration policy §0](../architecture/migration-policy.md#0-scope) this ticket's diff touches no `apps/core/internal/models/` or `apps/core/migrations/` path.
- Interface boundaries consumed:
  - `booking.APIError` and its `Status` / `Message` fields (`apps/core/internal/booking/errors.go`) — owned by the booking domain; this ticket reads them and changes no constructor, constant or field.
  - `status.Error` / `codes.*` (gRPC status package) — external library; this ticket only selects existing codes and preserves the existing message argument shape.
  - `logBookingFailure` and `bookingCauseOther` (TKT-394 taxonomy) — owned by TKT-394; this ticket leaves the default branch's call byte-identical.
  - `booking.CallerIdentityResolver` / `ResolveIdentity` — owned by booking; not consumed or edited here.

## Reproduction

**Steps to reproduce**

1. At a HEAD that includes the closed TKT-394 fix (`3877a893b`), use tenant `ggwp` and the consumer caller whose JWT `sub` is `4f599096-3a1e-507e-a9d2-ab3993eb445d` — its id **is** in `tenant_ggwp.ident`, so identity resolution succeeds.
2. Drive a booking read that produces a domain 401 (e.g. a `deny401()` path from `authz.go:164-167/219`) or a domain 409 (e.g. a conflict from `payment.go:409` or `service.go:549/981/1152/1166`).
3. Let the domain error reach `mapAPIErrorToGRPC` (`apps/core/internal/server/booking_grpc.go:514`).
4. Observe the structured failure log and the gRPC status returned to the caller.

**Expected:** a 401 domain error surfaces as `codes.Unauthenticated`; a 409 domain error surfaces as `codes.Aborted`; each carries the domain `Message`.

**Actual:** both fall into the `default` branch (`booking_grpc.go:527-532`), which logs `cause_class":"other"` with the empty-hash fingerprint `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` and returns `codes.Unavailable`; the caller cannot distinguish an auth failure or a state conflict from a downstream outage.

**Reproduces on:** local dev stack / live structured logs, 2026-11-23, HEAD `3877a893b`.

**The fix** (to land under `Refs: TKT-397`; line numbers at HEAD `3877a893b`):

- `apps/core/internal/server/booking_grpc.go:518` — insert two cases into the switch, each carrying `apiErr.Message` unchanged:
  - `case booking.StatusUnauthorized: return status.Error(codes.Unauthenticated, apiErr.Message)`
  - `case booking.StatusConflict: return status.Error(codes.Aborted, apiErr.Message)`
- Leave the four existing cases (`:519-526`) and the `default` branch (`:527-532`) byte-identical, including the `logBookingFailure(..., bookingCauseOther, "")` call and its empty subject (by design).
- Add `apps/core/internal/server/booking_map_identity_test.go` with `TestMapAPIErrorToGRPCStatusCoverage`.

No domain, gateway, proto, schema or migration change is part of this fix.

## Implementation details

- The switch is inside `mapAPIErrorToGRPC` at `booking_grpc.go:518`; the two new cases are added adjacent to the existing cases and use the same `status.Error(code, apiErr.Message)` shape, so R6 is satisfied by construction. No new string literal is introduced.
- Observable behavior: `status.Code(err)` is the single assertion surface for the code mapping; `status.Convert(err).Message()` is the assertion surface for message preservation. Do not assert on raw error strings or log text.
- Hermetic fixture `apps/core/internal/server/booking_map_identity_test.go`: `TestMapAPIErrorToGRPCStatusCoverage` is a single table-driven function (a loop over the six `booking.Status*` values) with **no `t.Run` subtests**, so exactly one `--- PASS:` line exists and the AC1 count guard stays exact. It asserts, per row, `require.Equal(t, wantCode, status.Code(err))` and `require.Equal(t, apiErr.Message, status.Convert(err).Message())`. `codes.Aborted` is the chosen mapping for 409 (state-conflict semantics), not `codes.AlreadyExists` (which implies a duplicate resource).
- Interface boundaries: this ticket consumes `booking.APIError` read-only and does not edit `apps/core/internal/booking/errors.go`; it consumes the gRPC `status`/`codes` package unchanged; it leaves the TKT-394 `logBookingFailure` default branch and closed cause-class taxonomy byte-identical.
- Commit discipline: stage this ticket's slice with explicit pathspec (`git add -- <paths>`), never a blanket add, because the shared tree carries many foreign modifications. Verify the staged diff contains only the two switch cases and the new fixture. Landing commits carry `Refs: TKT-397`.

## Plan

1. Promotion gate first: the Supervisor's two read-only pre-flight lanes execute every AC bar and return ACCEPT at one HEAD; this document-only cut is not authorization to implement. Dispatch remains the user's explicit ruling.
2. Implementer: add the two switch cases in `booking_grpc.go` and `booking_map_identity_test.go`; commit atomically under `Refs: TKT-397` with explicit pathspec.
3. Testing agent: run AC1 with coverage (`cd apps/core && go test ./internal/server -coverprofile=coverage.out -run '^TestMapAPIErrorToGRPCStatusCoverage$' -count=1 -v`, then `go tool cover -func=coverage.out`), paste outputs into `## Verification`.
4. QA agent: run the AC2, AC3 and AC5 static/toolchain guards.
5. Team lead: perform the QA-stage code review on the committed slice (seven criteria, `A` floor, never the implementer) and file the per-criterion findings and grade in `## Audit`.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage, run static analysis (`go vet ./...`), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-23 | Cut as a narrow P1 bugfix, separate from TKT-396 and the closed TKT-394 | The root cause is a transport mapping gap for two defined statuses, not the identity ceremony (TKT-396) or the slug/UUID argument (TKT-394). P1 matches the index band "committed code returning the wrong status ... for a caller that exists today" with no security, integrity or money consequence. | Folding into TKT-396 (rejected: different code path and owner; TKT-396 is P0 auth, this is a mapper correctness defect); reopening TKT-394 (rejected: closed, different concern); P0 (rejected: no active breach — identity for this caller resolves). |
| 2026-11-23 | 409 → `codes.Aborted`, not `codes.AlreadyExists` | The 409 emissions in `payment.go:409` and `service.go:549/981/1152/1166` are state conflicts (transition against current state), not duplicate-resource creation. `Aborted` conveys concurrent state conflict; `AlreadyExists` would assert a resource already exists, which is false for these paths. | `codes.AlreadyExists` (rejected: wrong semantics — implies duplicate creation); `codes.FailedPrecondition` (rejected: already used for 422 and would conflate two distinct classes). |
| 2026-11-23 | Keep the default `other` branch and the empty-subject fingerprint byte-identical | The empty-hash fingerprint `e3b0c442…` is the documented by-design result of passing `""` in the default branch; it is TKT-394's closed taxonomy, not a defect. Genuinely unknown statuses must still fail closed through that path with no raw prose. | Removing or widening the default branch (rejected: would let unknown statuses escape the closed taxonomy); logging `apiErr.Message` there (rejected: R6/R8 no raw prose in logs). |
| 2026-11-23 | Preserve `apiErr.Message` in every `status.Error`; invent no copy | Fail-closed transport mapping must not rewrite user-visible domain text or add prose that could leak internal detail. Reusing the existing argument keeps R6 mechanical. | Generic replacement messages (rejected: contract drift and new prose); dropping the message (rejected: would break callers that branch on it). |
| 2026-11-23 | Tags `backend, booking` (two tags) | Both are in the README's canonical taxonomy; the mapper is a backend transport concern for the booking domain. Max 3 honored without padding. | Adding `api` or `gateway` (rejected: neither is in the canonical taxonomy; gateway is explicitly out of scope). |
| 2026-11-23 | All requirements carry `Supersedes: none`; no ADR pin touched | `mapAPIErrorToGRPC` is transport error mapping and no accepted ADR pins its code choices. The closed taxonomy it consumes is owned by TKT-394 and is left unchanged, so there is nothing to supersede. | Recording an ADR amendment (rejected: no pin exists to supersede). |
| 2026-11-23 | Migration policy §0 explicitly out of scope | The fix changes two switch cases and adds a test; it adds no column, table, constraint or DDL and touches no `models/` or `migrations/` path. | Running the Go-first chain (rejected: no schema change exists to migrate). |
| 2026-11-23 | Hermetic fixture is one table-driven function with no `t.Run` subtests; every AC is fail-closed | The promotion loop executes AC bars mechanically. A single function yields exactly one `--- PASS:` line so the count guard is exact; positive `status.Code`/`Message` assertions and PASS-count plus source-existence guards make a missing fixture or zero-test run fail. | Subtests per status (rejected: would make the `= 1` PASS count guard wrong); unguarded `-run` selectors (rejected: Go exits 0 on "no tests to run"); `NoError`-only assertions (rejected: green when no status is checked). |
| 2026-11-23 | Draft cut only — no status flip, AC tick, session append or dispatch | The Supervisor owns the later draft-ticket pre-flight, promotion and dispatch. The session file `docs/sessions/2026-11-23.md` is an active shared file; appending here is an interleave hazard. | Flipping status or ticking ACs now (rejected: gates not run); appending to the session file (rejected: shared-file interleave; precedent TKT-395). |
| 2026-11-23 | Pass-1 technical pre-flight fix: re-scope AC2 bar 3 to `mapAPIErrorToGRPC` and harden AC1 AC5 count bars | The technical lane returned HOLD on AC2 bar 3 alone: at HEAD `998f37e5` the file-wide `grep -cF 'case booking.Status'` printed `12` against the expected `6`, and it would print `14` after the two new cases land because `toProtoStatus` at `booking_grpc.go:468-488` legitimately carries 8 state cases. Re-scoping the count to the function body via `sed -n '/^func mapAPIErrorToGRPC(/,/^}/p'` keeps the expected `6` and guards the mapper switch itself, not a file-wide artifact. AC1 guard 3 now starts with `test -f ... &&` so an absent fixture fails closed in isolation; AC1 and AC5 prose now state that a `grep -c` count bar prints the expected `0` while exiting 1 on a zero count, so the printed value is the pass condition. Status stays `draft`, no AC ticked, no code or other ticket text touched. | Bumping the expected count to `14` (rejected: pins a file-wide artifact that tracks `toProtoStatus` and stops guarding the mapper switch); removing the count guard (rejected: drops R3/R5 enforcement); editing `toProtoStatus` (rejected: its 8 state cases are correct and out of scope). |
| 2026-11-23 | **Draft → open auto-promotion** — pass-2 pre-flight returned ACCEPT from both read-only lanes at HEAD `6b38c84d` (technical ACCEPT; lifecycle 13/13 ACCEPT); `Status` and the README index status cell flip to `open` in this commit as the flip's record; ACs stay unticked and implementation dispatch is a separate user ruling | Both lanes re-read the ticket at the single HEAD `6b38c84d` and returned ACCEPT. Pass history: pass 1 — both read-only technical lanes returned HOLD on class-3 (unmeetable) AC bars; the technical lane's blocker was AC2 bar 3, where the file-wide `grep -cF 'case booking.Status'` printed `12` against the expected `6` (and would print `14` after the two new cases land because `toProtoStatus` at `booking_grpc.go:468-488` legitimately carries 8 state cases). The fix landed at `6b38c84d`: AC2 bar 3 was re-scoped to the `mapAPIErrorToGRPC` function body via `sed -n '/^func mapAPIErrorToGRPC(/,/^}/p'` (keeping the expected `6`), AC1 guard 3 was hardened with `test -f ... &&`, and AC1/AC5 prose now state that a `grep -c` count bar prints the expected `0` while exiting 1 on a zero count. Pass 2 — both lanes re-read the amended ticket and returned ACCEPT (technical ACCEPT; lifecycle 13/13 ACCEPT) at HEAD `6b38c84d`, with every AC pass bar executed. Under the standing **2026-11-14 draft→open auto-promotion ruling (TKT-258 lineage)**, all-ACCEPT at one HEAD flips `Status: draft → open` in the same commit as its record, with the README index row mirrored and no separate dispatch instruction required. Non-blocking disclosure (reports-only — do NOT act): the doc-integrity coverage probe records "no session section names the ticket" for this ticket's committed slices; that probe is a reporting-only lower bound and this flip neither appends a session section nor treats the observation as a gate. Prior decision rows remain byte-identical (append-only). | Holding at `draft` pending a separate flip instruction (rejected — the 2026-11-14 ruling flips automatically on all-ACCEPT at one HEAD); ticking any AC or dispatching the build in this commit (rejected — ACs stay unticked until close and dispatch is the user's separate ruling); mirroring the status cell without the README row edit (rejected — the flip rule requires the index mirror); rewriting or padding any prior decision row (rejected — append-only, supersede by addition only); acting on the coverage-probe disclosure (rejected — reports-only, no gate, no session append in a flip commit). |
| 2026-11-23 | Implementation landed two cases and the hermetic fixture; pre-existing 409 assertion left for lead ruling | R1/R2 and the pinned fixture require 401 to codes.Unauthenticated and 409 to codes.Aborted, so those two cases were added adjacent to the existing four while the four existing case lines and the default branch stayed byte-identical. 409 uses codes.Aborted rather than codes.AlreadyExists because the cited emissions are state conflicts, and the domain Message is reused unchanged so no new prose or PII path appears. Full-package verification exposed one existing subtest, TestConfirmBookingWritePath/illegal_transition_refusal_folds_through_the_existing_sentinel_map at booking_grpc_write_test.go:145-158, asserting the pre-TKT-397 409 to codes.Unavailable contract with a comment calling remapping out of scope; it now fails by construction under R2. TKT-397 Scope and Implementation details authorize exactly two files and state the staged diff contains only the two switch cases plus the new fixture, so editing that sibling test is a contract decision outside this implementer lane. It was left untouched, the committed slice kept narrow, and the conflict escalated to the team lead with a recommendation to amend this ticket scope or open a follow-up that updates the stale assertion to codes.Aborted. All five AC pass bars were run verbatim and are green; the fixture is hermetic with no infra. Three other full-package failures are unrelated to this change. | Editing the stale sibling test (rejected: contradicts the explicit two-file staged-diff rule and is an unauthorized contract decision; escalated instead); mapping 409 to codes.AlreadyExists or codes.FailedPrecondition (rejected: wrong state-conflict semantics and conflation with 422); touching the default branch, the four existing cases or toProtoStatus (rejected: R4/R5 byte-identical requirement and out of scope); dismissing the sentinel-map failure as foreign-tree noise (rejected: unlike the three unrelated failures it is directly caused by the required 409 remap). |
| 2026-11-23 | Lead ruling applied: stale 409 assertion updated as an in-scope consequence of R2 | The Supervisor ruled that the pre-TKT-397 assertion in the sibling test is a direct consequence of R2 and that leaving it red fails the QA gate, so updating it is in scope rather than a drive-by refactor. Changed only apps/core/internal/server/booking_grpc_write_test.go:146-148 (stale three-line comment replaced) and :155 (codes.Unavailable to codes.Aborted in the illegal-transition subtest); the subtest name, its other two assertions and every other test are byte-identical. TestConfirmBookingWritePath now passes all subtests with the Aborted expectation and the AC1 mapper fixture stays green. The three disclosed unrelated full-package failures remain untouched as residuals. | Leaving the sibling test red (rejected by lead ruling: the QA gate fails); renaming the subtest or changing its other assertions (rejected: not required by R2); touching the three unrelated failures (rejected: foreign-tree residuals outside this ticket); widening the code mapper change again (rejected: already landed and correct). |

## Acceptance criteria

- [ ] **AC1 — All six statuses map correctly and messages are preserved (R1, R2, R4, R6).** Pass bar: `mkdir -p tmp && (cd apps/core && go test ./internal/server -run '^TestMapAPIErrorToGRPCStatusCoverage$' -count=1 -v) 2>&1 | tee tmp/tkt397-mapper.out` → the capture shows exactly one `--- PASS: TestMapAPIErrorToGRPCStatusCoverage` followed by `ok`. FAIL-CLOSED GUARDS: (1) `grep -cE '^[[:space:]]*--- PASS: TestMapAPIErrorToGRPCStatusCoverage' tmp/tkt397-mapper.out` → prints `1`; (2) `grep -qF 'func TestMapAPIErrorToGRPCStatusCoverage' apps/core/internal/server/booking_map_identity_test.go` → exit 0; (3) `test -f apps/core/internal/server/booking_map_identity_test.go && grep -cF 't.Run(' apps/core/internal/server/booking_map_identity_test.go` → prints `0` (no subtests, so guard (1) is exact; the `test -f` makes the guard fail closed on an absent file in isolation); (4) `grep -qF 'status.Code(err)' apps/core/internal/server/booking_map_identity_test.go` → exit 0; (5) `grep -qF '.Message()' apps/core/internal/server/booking_map_identity_test.go` → exit 0. The fixture MUST assert positive `status.Code` equality for 401→`codes.Unauthenticated`, 409→`codes.Aborted`, 403→`codes.PermissionDenied`, 404→`codes.NotFound`, 422→`codes.FailedPrecondition`, 500→`codes.Internal` and `Message` equality for each; a fixture missing any of these fails R1/R2/R4/R6. Note: the `grep -c` bar at guard (3) prints the expected `0` but exits 1 on a zero count, so the pass condition is the printed value, not the exit code — a close agent running under `set -e` must not misread that exit as a failure.
- [ ] **AC2 — No defined status is unmapped (R3, R5).** Pass bar: `grep -cE '^[[:space:]]*Status[A-Za-z]+[[:space:]]*=[[:space:]]*[0-9]+' apps/core/internal/booking/errors.go` → prints `6` (a new constant without a case makes this fail); then `for c in StatusUnauthorized StatusForbidden StatusNotFound StatusConflict StatusUnprocessable StatusInternal; do grep -cF "case booking.$c:" apps/core/internal/server/booking_grpc.go; done` → prints `1` six times (any `0` fails); then `sed -n '/^func mapAPIErrorToGRPC(/,/^}/p' apps/core/internal/server/booking_grpc.go | grep -cF 'case booking.Status'` → prints `6` (no extra case inside `mapAPIErrorToGRPC`; `toProtoStatus` at `:468-488` legitimately carries 8 state cases). The default branch is proved intact by AC5.
- [ ] **AC3 — Toolchain and gates clean (R10).** Pass bar, in order: `cd apps/core && go build ./... && go vet ./...` → exit 0; from repo root `PSET=$(git log --format='%H' --grep='Refs: TKT-397' | while read s; do git show --pretty=format: --name-only "$s"; done | grep '\.go$' | sort -u); test -n "$PSET" && printf '%s\n' "$PSET" | xargs -r gofmt -l` → exit 0 and prints nothing (the `test -n` makes an empty path set fail closed); `bash scripts/gate-go-deprecated.sh` → exit 0; `node scripts/gate-doc-integrity.mjs` → exit 0 with `REGRESSION=0` (HISTORICAL-DISCLOSED reported, never rewritten); `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs` → exit 0 each. No gate is waived.
- [ ] **AC4 — Only the allowed path set lands (R7, R9).** Pass bar: `PSET=$(git log --format='%H' --grep='Refs: TKT-397' | while read s; do git show --pretty=format: --name-only "$s"; done | sort -u); test -n "$PSET"; printf '%s\n' "$PSET" | grep -vE '^apps/core/internal/server/|^docs/tickets/|^docs/sessions/' | grep -c .` → prints `0`; and `printf '%s\n' "$PSET" | grep -cE 'apps/core/internal/booking/|apps/gateway/|apps/web/|apps/web-e2e/|apps/core/migrations/|apps/core/internal/models/|\.proto$'` → prints `0`. Both directions are checked and the `test -n` makes an empty set fail closed.
- [ ] **AC5 — Default closed class and log hygiene intact (R5, R6, R8).** Pass bar: `grep -qF 'logBookingFailure("booking.mapAPIErrorToGRPC", bookingCauseOther, "")' apps/core/internal/server/booking_grpc.go` → exit 0; `grep -qF 'return status.Error(codes.Unavailable, apiErr.Message)' apps/core/internal/server/booking_grpc.go` → exit 0; then `ADDED=$(git log --format='%H' --grep='Refs: TKT-397' | while read s; do git show --pretty=format: --unified=0 "$s"; done | grep -E '^\+[^+]' || true); test -n "$ADDED" && printf '%s\n' "$ADDED" | grep -icE 'err\.Error\(\)|log[A-Za-z]*\([^)]*(Message|email|token|bearer)'` → prints `0`. The `test -n` makes an empty diff fail closed. The empty-subject fingerprint is unchanged by AC4, which bars all non-`server/` production paths. Note: the `grep -icE` bar above prints the expected `0` but exits 1 on a zero count, so the pass condition is the printed value, not the exit code — a close agent running under `set -e` must not misread that exit as a failure.

## Verification

Commands to execute at close (not yet run at cut — Status is `draft`, every AC box unticked):

```
mkdir -p tmp && (cd apps/core && go test ./internal/server -run '^TestMapAPIErrorToGRPCStatusCoverage$' -count=1 -v) 2>&1 | tee tmp/tkt397-mapper.out
grep -cE '^[[:space:]]*--- PASS: TestMapAPIErrorToGRPCStatusCoverage' tmp/tkt397-mapper.out  → 1
grep -cE '^[[:space:]]*Status[A-Za-z]+[[:space:]]*=[[:space:]]*[0-9]+' apps/core/internal/booking/errors.go  → 6
cd apps/core && go build ./... && go vet ./...  → exit 0
bash scripts/gate-go-deprecated.sh  → exit 0
node scripts/gate-doc-integrity.mjs  → exit 0, REGRESSION=0
node scripts/gate-session-stamp-order.mjs && node scripts/gate-session-stamp-future.mjs  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

Rows are filed here by the owning agents as each gate runs; the doc-integrity gate is the final read-only gate and sits immediately above the close verdict. No rows exist at cut.

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Files touched (TKT-397)

| File | Date | Commit |
| ---- | ---- | ------ |
| <path> | <YYYY-MM-DD> | <short SHA> |

## Risks / open questions

- The 401 emission sites (`authz.go:164-167/219`) and 409 emission sites (`payment.go:409`, `service.go:549/981/1152/1166`) are cited for provenance only; this ticket does not edit them. If a status constant is added to `errors.go` by another lane before dispatch, AC2's count guard fails closed and the mapping set must be extended in this ticket or a follow-up owned explicitly.
- P1 reflects a live wrong-status defect with no security or money consequence; the full A-floor code review still applies to the delivered code under the QA gate.
- The shared tree carries many foreign modifications. The implementer owns committing only this ticket's slice under `Refs: TKT-397` by explicit pathspec; no other lane's work is staged, reverted or amended.
- Draft cut only: the Supervisor's pre-flight, promotion and user dispatch are separate later steps; this ticket does not authorize implementation.
