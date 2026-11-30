<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-416a — `sid` claim, `sid` denylist and `jti` family-reuse revocation (lettered child of TKT-416)

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security
- **Status:** done
- **Responsible agent:** backend-auth (implementer accountable once dispatched; pre-flight first)
- **Agents (lifecycle):** project-manager (author/cutter); backend-auth (implementer, pending); backend-qa (testing, pending); backend-lead (QA + closer, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md` (cut); `docs/sessions/2026-11-28.md` (ADR acceptance and specialist rulings)
- **Depends on:** [TKT-416 parent](TKT-416-remembered-session-continuity-implementation.md) (`draft`, coordination only — no implementation gate); [ADR-017b](../adr/ADR-017b-remembered-session-continuity.md) `accepted`. No dependency on 416b/416c/416d for START; the store seam is consumed by 416b, which owns its adapter.

## Goal

Core's frozen JWT profile gains a stable `sid`, the denylist keys on `sid` instead of a device fingerprint, refresh rotation emits a single-use `jti` whose reuse revokes the whole family, and the rotation seam is an extension of `AuthService.ExchangeAssertion` with a refresh-exchange mode — with no new public Core RPC and no numeric lifetime invented.

## Requirements

- **R1 — `sid` present and validated.** Both `Claims` and `jwtClaims` carry `sid`; any session-scoped validation path denies a token whose `sid` is absent, blank, whitespace-only or malformed and resolves to the exported sentinel `ErrSessionSIDMissing`. Supersedes: none.
- **R2 — `sid`-keyed denylist.** Revocation state is keyed by `sid`; fingerprint-only revocation is removed as an authorization decision. Supersedes: none.
- **R3 — Single-use `jti` and family revocation.** A refresh rotation consumes its `jti` once; a second presentation of the same `jti` revokes the refresh family. The named day-one carrier is `TestRefreshReuseRevokesChain`. Supersedes: none.
- **R4 — Rotation seam.** The refresh path is a refresh-exchange mode on `AuthService.ExchangeAssertion`; no `RefreshSession` RPC and no second mint contract. Supersedes: none.
- **R5 — TTL seam only.** `MintConfig.TTL` is the sole server-issued lifetime override; Core mint never reads a `remember` flag and no numeric duration is introduced by this ticket. Supersedes: none.
- **R6 — Fail-closed exposure.** No device fingerprint, IP or user-agent is an authorization input; errors are generic with no token or account enumeration; no token, credential or PII in logs. Supersedes: none.
- **R7 — Composed evidence.** This child owns exactly one close-time evidence line, `- Evidence: COMPOSED_416A_OK <sha>` (7–40 lowercase hex close-commit SHA), pasted into its `## Verification` at close; a token mentioned in a requirement, an owed-evidence table or an implementation note cannot satisfy the bar. Supersedes: none.
- **R8 — QA gates.** Testing, static, non-author `A`-floor code review and the read-only doc-integrity gate all precede close. Supersedes: none.

## Background / context

[ADR-017b D2](../adr/ADR-017b-remembered-session-continuity.md#decision) requires the `sid` amendment named at [account-device-continuity.md:103-114](../architecture/account-device-continuity.md#L103), because a fingerprint-keyed denylist cannot revoke "this session" once rotation mints a new token per refresh. [ADR-017b D8](../adr/ADR-017b-remembered-session-continuity.md#decision) names the rotation seam: extend `AuthService.ExchangeAssertion`; it explicitly rejects a new `RefreshSession` RPC. `TestRefreshReuseRevokesChain` is named at [TKT-070:468](TKT-070-OPAUTH-full-layer.md#L468) and is absent at cut (`rg -n 'TestRefreshReuse' apps/ proto/` → 0 hits). `Claims` currently carries `sub, tenant_id, roles, aud, iss, exp, iat, kid` with no `sid`/`jti` ([claims.go:14-18](../../apps/core/internal/authz/claims.go#L14-L18)); the denylist is a per-process fingerprint map ([mint.go:980-1040](../../apps/core/internal/authz/mint.go#L980-L1040)), and `InterimAccessTTL` is an interim fallback, not the override seam.

## Scope

- In scope:
  - `apps/core/internal/authz/claims.go` (and its wire mirror), `mint.go` denylist section, a new refresh-exchange mode on `AuthService.ExchangeAssertion` and its tests under `apps/core/internal/authz/`.
  - The `sid` sentinel, `sid` denylist keys, single-use `jti` and family-reuse revocation behavior.
- Out of scope / non-goals:
  - The durable `auth_sessions` table, migration and NATS bridge — [TKT-416b](TKT-416b-auth-sessions-and-subject-bridge.md).
  - BFF cookies and the refresh HTTP endpoint — [TKT-416c](TKT-416c-refresh-cookie-and-bff-consumer.md).
  - Client trigger and single-flight — [TKT-416d](TKT-416d-single-flight-refresh-and-signout.md).
  - Any lifetime value, any ADR edit, any proto addition, any non-local deployment.
- Boundary with consumed interfaces: the store used by revocation is consumed through an interface seam whose Postgres adapter and NATS bridge belong to 416b; this child owns the claim profile, the sentinel and the rotation decision, and never names a DSN, a NATS subject or a TTL number. The BFF consumes the rotation result over the existing Gateway-only path; this child does not own HTTP routes.

## Implementation details

- Add `sid string` to both `Claims` and `jwtClaims` with the JSON tag `sid`; add an exported sentinel `ErrSessionSIDMissing` in `internal/authz`. Every session-scoped validation path maps absent, blank, whitespace-only and malformed `sid` to that sentinel and denies — no fallback to fingerprint-only revocation.
- Move the denylist key from the device fingerprint to `sid`. The pinned API shape in `apps/core/internal/authz/mint.go` is `IsRevoked(sid string) bool` and `Revoke(sid string, expiryUnix int64)` methods on `*Denylist`, keyed only by the `sid` claim; no `raw`/fingerprint-keyed `IsRevoked` or `Revoke` predicate, overload or variant remains, and no authorization predicate reads an IP, user-agent or device fingerprint. The fingerprint may remain as an informational audit hint only.
- Add a refresh-exchange mode to `AuthService.ExchangeAssertion` in a new `apps/core/internal/authz/refresh_exchange.go`: the mode verifies the presented refresh token, enforces single-use `jti`, mints the rotated pair, and on reuse marks the whole `refresh_family_id` revoked. The mode is reached through `ExchangeAssertion` only — `refresh_exchange.go` contains the refresh branch of that exchange and defines no second mint entry point, no second mint contract and no `RefreshSession` symbol. No new proto message or RPC is added anywhere under `proto/`.
- The new table-driven tests live in `apps/core/internal/authz/sid_session_test.go` and `apps/core/internal/authz/refresh_exchange_test.go`, with pinned subtest case labels `sid_absent`, `sid_blank`, `sid_malformed`, `sid_valid`, `jti_single_use`, `jti_reuse_revokes_family` and `revoked_sid_denied`; the bars assert those labels actually ran and passed, so a skipped or absent case cannot pass silently.
- `MintConfig.TTL` stays the only lifetime override; `refresh_exchange.go` contains no duration literal and never reads `remember`.

## Prerequisites

| Item | Verified tree fact | Owner / reach | STOP line |
| ---- | ------------------ | ------------- | --------- |
| Pre-existing infra-dependent test excluded from every scoped suite bar | `TestSharedMembershipCensusIsClosedWorldAndNonVacuous` (`apps/core/internal/authz/memberships_census_bun_integration_test.go:312`) hardwires the durable cluster on port `5432` — admin DSN `postgres://csprng:<dev password>@localhost:5432/postgres?sslmode=disable` (`tenant_identity_bun_integration_test.go:66`), scratch/enforced DSNs `postgres://<role>:<dev password>@localhost:5432/<scratch-db>?sslmode=disable` (`:257`, `:280`) — and the role `csprng_rls_test` (`:72`). No role, database or port is provisioned by this ticket. | backend-qa runs the suites with `-skip 'TestSharedMembershipCensusIsClosedWorldAndNonVacuous'`; the excluded test remains owned by its own venue lane. | If a bar is RED for any reason other than an absent deliverable, stop and record the executed output; never edit the census test, never repoint it at the scratch venue on `15432`, and never improvise a role or database to force green. |

## Plan

1. Add the `sid` claim and sentinel with negative cases; then re-key the denylist.
2. Add the `ExchangeAssertion` refresh-exchange mode, single-use `jti`, family revocation and `TestRefreshReuseRevokesChain`.
3. Run the scoped suite, static gate and negative greps; paste evidence into `## Verification`.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit. Append the token to `tmp/tkt-416a/composed-evidence.txt` and paste one close-time `- Evidence: COMPOSED_416A_OK <sha>` line into `## Verification` before close.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Extend `AuthService.ExchangeAssertion` with a refresh-exchange mode rather than add a `RefreshSession` RPC. | [ADR-017b D8](../adr/ADR-017b-remembered-session-continuity.md#decision) rules this seam; a second mint contract and wire surface buys nothing over the existing one and would need a new proto surface. | **New `RefreshSession` RPC** (rejected: ADR explicitly rejects it). **Gateway-side rotation** (rejected: ADR-017 §0 makes Gateway proxy-only). |
| 2026-11-29 | Deny on a missing, blank or malformed `sid` with one sentinel instead of falling back to fingerprint revocation. | The ADR's fail-closed carrier requires a session-scoped path to refuse rather than treat the token as session-less; fingerprints are unstable and non-authoritative. | **Fingerprint fallback** (rejected: D5 forbids IP/UA/fingerprint as authorization input). **Treat absent `sid` as legacy and allow** (rejected: fail-open). |
| 2026-11-29 | Keep `MintConfig.TTL` as the only override and add no duration literal. | Both owners BLOCKED the OPEN ADR-017 §3/§7 lifetime values; a test fake needs no number. | **Use `InterimAccessTTL` as the remembered value** (rejected: interim fallback only, not an override seam). **Pin 15min/24h from `caching.md:23`** (rejected: non-binding and contradicted by code). |
| 2026-11-29 | Assert pinned subtest labels rather than inventing Go test function names beyond the ADR-named `TestRefreshReuseRevokesChain`. | The ADR names one required test; other cases need an executable carrier without fabricating an upstream test that does not exist. Subtest labels are byte-checkable and owned by this ticket. | **Invent further named tests** (rejected: no named carrier in the ADR). **Eyeball review of the deny branches** (rejected: not a mechanical bar). |
| 2026-11-29 | Wave-1 pre-flight fix: replace the bare composed token with a close-time evidence line `- Evidence: COMPOSED_416A_OK <sha>` and match that exact line with a 7–40 hex SHA in `## Verification`. | Executed evidence: the old section-scoped `grep -Fq COMPOSED_416A_OK` exited 0 at cut because the owed-evidence table row itself contains the literal token — a vacuous green that would satisfy the bar with no implementation. The evidence-line form is RED at cut (executed exit 1) and can only be satisfied by a pasted close-time line. | **Keep the owed-table token** (rejected: vacuous green). **Whole-file grep** (rejected: an Implementation-details mention would satisfy it). **Token without a SHA** (rejected: no traceable landing commit). |
| 2026-11-29 | Wave-1 pre-flight fix: make AC2/AC5 fail closed on captured `go test -v` output — require each pinned `--- PASS: .*<label>` line and no `--- FAIL` line — and apply the same verified `-skip` form to every suite-driving bar. | Executed proof: the old `awk '/--- FAIL/{exit 1} END{exit !(a&&b&&c)}'` printed exit 0 on input containing all three labels plus `--- FAIL`, because `END` overrides the earlier exit. Real `-v` output prints the label before a failure, so label-presence alone was fail-open. The pre-existing census integration test hardwires the durable 5432 cluster and role `csprng_rls_test` and makes the raw suite RED for an environmental reason; the verified `-skip` form runs clean (exit 0, 74.9% coverage) and keeps every bar RED at cut only because the deliverable labels are absent. | **`awk END{exit !(a&&b&&c)}`** (rejected: fail-open on a real FAIL). **Raw suite with no `-skip`** (rejected: RED on a pre-existing infra condition, not on an absent deliverable). **Edit the census test to remove the venue dependency** (rejected: hides the real blocker and touches another lane's asset). |
| 2026-11-29 | Wave-1 pre-flight fix: pin the denylist API shape to `sid` (`IsRevoked(sid string) bool`, `Revoke(sid string, expiryUnix int64)` on `*Denylist`) and add a single-outcome bar forbidding a fingerprint-keyed predicate in `mint.go`. | The pre-existing API is `Revoke(raw string, expiryUnix int64)` / `IsRevoked(raw string)` keyed by token fingerprint (`mint.go:1000`, `:1020`); without a pinned shape the implementer can keep that key and still pass the label-based ACs. The new bar is guarded by the pinned new file `refresh_exchange.go`, so it is RED at cut for deliverable absence and enforces the shape at close. | **Leave the key to the implementer** (rejected: the ACs test behavior, not the key, so the contract can drift). **Bare negative grep with no existence guard** (rejected: green while `mint.go` still holds a fingerprint predicate). **Fingerprint-keyed variant kept for compatibility** (rejected: D5 forbids fingerprint as an authorization input). |
| 2026-11-29 | Wave-1 pre-flight fix: add a positive bar requiring `refresh_exchange.go` to route through `ExchangeAssertion` and no second mint contract. | ADR-017b D8 names `AuthService.ExchangeAssertion` as the one rotation seam. A negative-only "no `RefreshSession`" bar (AC6) already passed at cut (executed exit 0); a positive carrier is needed so a second mint entry point cannot pass by omission. The bar is RED at cut because the pinned file is absent. | **Rely on AC6 alone** (rejected: vacuous green — no new RPC exists at cut). **Allow a second mint helper** (rejected: ADR rejects a second contract). |
| 2026-11-29 | Wave-1 pre-flight fix: require `test -f` on both scanned files before AC8's negative device-input grep. | Executed evidence: the old `! grep -rniE ... refresh_exchange.go sid_session_test.go` exited 0 at cut while both files were absent (grep exited 2 on missing operands, inverted by `!`) and printed `NO_DEVICE_AUTHZ`. Existence guards make the bar RED for deliverable absence instead of asserting a property of nothing. | **Bare `! grep` over absent paths** (rejected: vacuous green). **Grep only the existing `mint.go`** (rejected: that file already contains audit-only fingerprint references, so the negative would never be meaningful). |
| 2026-11-29 | Promote TKT-416a from `draft` to `open` on wave-1 dual pre-flight ACCEPT at HEAD `ba4b68a85b49ca90723e11f4d43cbd1a41de7eb8` (backend-lead technical A−; devops-qa lifecycle A−), under the standing draft-to-open auto-promotion ruling (TKT-258, 2026-11-14 directive). | Both read-only halves ACCEPTed at one HEAD with no fold between them. All AC bars were executed: deliverable-dependent bars RED solely under §2a, no vacuous green, no comment/token self-satisfaction. This flip rides the same commit as its README index row and parent `## Subtickets` status-cell mirror; AC boxes stay unticked because promotion is not close. Implementation dispatch remains the user's explicit ruling. | Promote on one half only (rejected: dual ACCEPT required at one HEAD). Tick ACs at promotion (rejected: AC boxes are close bars and deliverables are absent). Treat this flip as dispatch (rejected: implementation requires the user's explicit ruling). |

## Acceptance criteria

- [x] **AC1 — `sid` is present on minted access JWTs and validated on session-scoped paths. (R1)** Pass bar: `bash -c 'grep -Fq "sid" apps/core/internal/authz/claims.go && grep -Fq "ErrSessionSIDMissing" apps/core/internal/authz/claims.go && cd apps/core && go test ./internal/authz/ -count=1 -v -skip "TestSharedMembershipCensusIsClosedWorldAndNonVacuous" 2>&1 | grep -c -- "--- PASS: .*sid_valid"' ` → exit 0 with stdout at least `1` (a skipped or absent case prints `0` and fails).
- [x] **AC2 — Missing, blank and malformed `sid` each deny. (R1)** Pass bar: `bash -c 'out=$(cd apps/core && go test ./internal/authz/ -count=1 -v -skip "TestSharedMembershipCensusIsClosedWorldAndNonVacuous" 2>&1); for c in sid_absent sid_blank sid_malformed; do printf "%s\n" "$out" | grep -q -- "--- PASS: .*$c" || exit 1; done; ! printf "%s\n" "$out" | grep -q -- "--- FAIL" && echo SID_NEGATIVES_DENIED'` → exit 0, stdout `SID_NEGATIVES_DENIED`; a missing label or any `--- FAIL` line exits 1. The captured output is read before the verdict, so a failure printing its label before `--- FAIL` cannot pass.
- [x] **AC3 — `TestRefreshReuseRevokesChain` exists and passes against the `ExchangeAssertion` refresh mode. (R3, R4)** Pass bar: `bash -c 'grep -Fq "TestRefreshReuseRevokesChain" apps/core/internal/authz/refresh_exchange_test.go && cd apps/core && go test ./internal/authz/ -run "^TestRefreshReuseRevokesChain$" -count=1 -v -skip "TestSharedMembershipCensusIsClosedWorldAndNonVacuous" 2>&1 | grep -c "^--- PASS: TestRefreshReuseRevokesChain"' ` → exit 0 with stdout `1`.
- [x] **AC4 — A revoked `sid` is denied on the next request. (R1, R2)** Pass bar: `bash -c 'cd apps/core && go test ./internal/authz/ -count=1 -v -skip "TestSharedMembershipCensusIsClosedWorldAndNonVacuous" 2>&1 | grep -c -- "--- PASS: .*revoked_sid_denied"'` → exit 0 with stdout at least `1`.
- [x] **AC5 — Single-use `jti` with family-wide revocation is exercised. (R3)** Pass bar: `bash -c 'out=$(cd apps/core && go test ./internal/authz/ -count=1 -v -skip "TestSharedMembershipCensusIsClosedWorldAndNonVacuous" 2>&1); for c in jti_single_use jti_reuse_revokes_family; do printf "%s\n" "$out" | grep -q -- "--- PASS: .*$c" || exit 1; done; ! printf "%s\n" "$out" | grep -q -- "--- FAIL" && echo JTI_SINGLE_USE_OK'` → exit 0, stdout `JTI_SINGLE_USE_OK`; a missing label or any `--- FAIL` line exits 1.
- [x] **AC6 — No `RefreshSession` RPC or second mint contract. (R4)** Pass bar: `bash -c '! grep -rni "RefreshSession" proto/ apps/core/internal/server/ --include="*.proto" --include="*.go" && echo NO_NEW_RPC'` → exit 0, stdout `NO_NEW_RPC`.
- [x] **AC7 — `MintConfig.TTL` is the only lifetime seam; no numeric duration or `remember` in Core mint. (R5)** Pass bar: `bash -c 'test -f apps/core/internal/authz/refresh_exchange.go && grep -Fq "MintConfig.TTL" apps/core/internal/authz/mint.go && ! grep -qE "time\.(Hour|Minute|Second)|remember" apps/core/internal/authz/refresh_exchange.go && echo TTL_SEAM_OK'` → exit 0, stdout `TTL_SEAM_OK`.
- [x] **AC8 — No fingerprint, IP or user-agent authorization input and no token/PII in logs. (R6)** Pass bar: `bash -c 'test -f apps/core/internal/authz/refresh_exchange.go && test -f apps/core/internal/authz/sid_session_test.go && ! grep -rniE "UserAgent\(\)|RemoteAddr|fingerprint" apps/core/internal/authz/refresh_exchange.go apps/core/internal/authz/sid_session_test.go && echo NO_DEVICE_AUTHZ'` → exit 0, stdout `NO_DEVICE_AUTHZ`; either absent file exits 1.
- [x] **AC9 — Composed evidence line is pasted at close. (R7)** Pass bar: after AC1–AC8 and AC11–AC12 are green, append the token to `tmp/tkt-416a/composed-evidence.txt` and paste exactly one close-time line `- Evidence: COMPOSED_416A_OK <sha>` into this ticket's `## Verification`, then run `bash -c 'awk "/^## Verification/{v=1;next} /^## /{v=0} v" docs/tickets/TKT-416a-sid-claim-and-refresh-rotation.md | grep -Eq "^- Evidence: COMPOSED_416A_OK [0-9a-f]{7,40}$" && echo TOKEN_416A_PRESENT'` → exit 0, stdout `TOKEN_416A_PRESENT`. At cut the evidence line is absent (executed exit 1) — RED for the absent deliverable; a bare token in any table or note does not match. No box is ticked by this cut.
- [x] **AC10 — Scoped Go gates are green. (R8)** Pass bar: `bash -c 'cd apps/core && go vet ./internal/authz/ && go test ./internal/authz/ -count=1 -skip "TestSharedMembershipCensusIsClosedWorldAndNonVacuous" -coverprofile=coverage.out >/dev/null && go tool cover -func=coverage.out | tail -1'` → exit 0 with a total line showing ≥60% statement coverage for `internal/authz`. This bar is GREEN at cut (executed exit 0, `total: 74.9%`): it measures the existing package floor, not the deliverable, and is kept as a gate the landing must not regress.
- [x] **AC11 — No fingerprint-keyed denylist predicate remains. (R2, R4)** Pass bar: `bash -c 'test -f apps/core/internal/authz/refresh_exchange.go && ! grep -qE "(IsRevoked|Revoke)\([^)]*(raw|fingerprint|fp)" apps/core/internal/authz/mint.go && echo NO_FINGERPRINT_DENYLIST_OK'` → exit 0, stdout `NO_FINGERPRINT_DENYLIST_OK`; the missing new file or a surviving raw/fingerprint-keyed predicate exits 1. The `sid` API shape is pinned in Implementation details.
- [x] **AC12 — Rotation routes through `ExchangeAssertion`. (R4)** Pass bar: `bash -c 'test -f apps/core/internal/authz/refresh_exchange.go && grep -Fq "ExchangeAssertion" apps/core/internal/authz/refresh_exchange.go && echo ROTATION_VIA_EXCHANGE_ASSERTION_OK'` → exit 0, stdout `ROTATION_VIA_EXCHANGE_ASSERTION_OK`; a missing file or a file that does not route through the named exchange exits 1. AC6 already forbids a new RPC; this bar requires the chosen seam to exist.

## Verification

Commands run and their evidence. At cut (executed 2026-11-29): AC1, AC2, AC3, AC4, AC5, AC7, AC8, AC9, AC11 and AC12 exit 1 — RED solely because the deliverable is absent; AC6 exits 0 (`NO_NEW_RPC`, a negative invariant) and AC10 exits 0 (`total: 74.9%`, the pre-existing coverage floor). Every owed row below is still unmet.

| AC | Owner | Command | Owed evidence at close |
| -- | ----- | ------- | ---------------------- |
| AC1–AC8, AC11–AC12 | backend-qa | the exact bars in the AC lines | exit + stdout pasted verbatim, including the `--- PASS` label counts |
| AC9 | backend-auth | section-scoped close-time evidence-line match | exit 0, stdout `TOKEN_416A_PRESENT` |
| AC10 | backend-qa / backend-lead | `go vet` + coverage run | exit 0, total coverage line ≥60% (already green at cut; must not regress) |
| Static + review | backend-lead | `go build ./...`, `go vet ./...`, `go tool staticcheck -checks SA1019 ./...`, code review | exit 0; grade `A`/`A+` with seven criteria in `## Audit` |

### Delivery-time bars (2026-11-29)

Executed by `backend-auth` at implementation time from the repository root. Every command below is the AC's Pass bar verbatim; exit and stdout are pasted as observed. AC9 is a CLOSE bar: it is deliberately RED here and is owed at close by the lead, not faked by this lane.

- AC1 — `bash -c 'grep -Fq "sid" apps/core/internal/authz/claims.go && grep -Fq "ErrSessionSIDMissing" apps/core/internal/authz/claims.go && cd apps/core && go test ./internal/authz/ -count=1 -v -skip "TestSharedMembershipCensusIsClosedWorldAndNonVacuous" 2>&1 | grep -c -- "--- PASS: .*sid_valid"'` → exit 0, stdout `1`.
- AC2 — `bash -c 'out=$(cd apps/core && go test ./internal/authz/ -count=1 -v -skip "TestSharedMembershipCensusIsClosedWorldAndNonVacuous" 2>&1); for c in sid_absent sid_blank sid_malformed; do printf "%s\n" "$out" | grep -q -- "--- PASS: .*$c" || exit 1; done; ! printf "%s\n" "$out" | grep -q -- "--- FAIL" && echo SID_NEGATIVES_DENIED'` → exit 0, stdout `SID_NEGATIVES_DENIED`.
- AC3 — `bash -c 'grep -Fq "TestRefreshReuseRevokesChain" apps/core/internal/authz/refresh_exchange_test.go && cd apps/core && go test ./internal/authz/ -run "^TestRefreshReuseRevokesChain$" -count=1 -v -skip "TestSharedMembershipCensusIsClosedWorldAndNonVacuous" 2>&1 | grep -c "^--- PASS: TestRefreshReuseRevokesChain"'` → exit 0, stdout `1`.
- AC4 — `bash -c 'cd apps/core && go test ./internal/authz/ -count=1 -v -skip "TestSharedMembershipCensusIsClosedWorldAndNonVacuous" 2>&1 | grep -c -- "--- PASS: .*revoked_sid_denied"'` → exit 0, stdout `1`.
- AC5 — `bash -c 'out=$(cd apps/core && go test ./internal/authz/ -count=1 -v -skip "TestSharedMembershipCensusIsClosedWorldAndNonVacuous" 2>&1); for c in jti_single_use jti_reuse_revokes_family; do printf "%s\n" "$out" | grep -q -- "--- PASS: .*$c" || exit 1; done; ! printf "%s\n" "$out" | grep -q -- "--- FAIL" && echo JTI_SINGLE_USE_OK'` → exit 0, stdout `JTI_SINGLE_USE_OK`.
- AC6 — `bash -c '! grep -rni "RefreshSession" proto/ apps/core/internal/server/ --include="*.proto" --include="*.go" && echo NO_NEW_RPC'` → exit 0, stdout `NO_NEW_RPC`.
- AC7 — `bash -c 'test -f apps/core/internal/authz/refresh_exchange.go && grep -Fq "MintConfig.TTL" apps/core/internal/authz/mint.go && ! grep -qE "time\.(Hour|Minute|Second)|remember" apps/core/internal/authz/refresh_exchange.go && echo TTL_SEAM_OK'` → exit 0, stdout `TTL_SEAM_OK`.
- AC8 — `bash -c 'test -f apps/core/internal/authz/refresh_exchange.go && test -f apps/core/internal/authz/sid_session_test.go && ! grep -rniE "UserAgent\(\)|RemoteAddr|fingerprint" apps/core/internal/authz/refresh_exchange.go apps/core/internal/authz/sid_session_test.go && echo NO_DEVICE_AUTHZ'` → exit 0, stdout `NO_DEVICE_AUTHZ`.
- AC9 — section-scoped close-time evidence-line bar (`awk "/^## Verification/{v=1;next} /^## /{v=0} v" … | grep -Eq "^- Evidence: COMPOSED_416A_OK [0-9a-f]{7,40}$" && echo TOKEN_416A_PRESENT`) → exit 1, stdout empty. OWED AT CLOSE: no evidence line is pasted by the implementer; no box is ticked here.
- AC10 — `bash -c 'cd apps/core && go vet ./internal/authz/ && go test ./internal/authz/ -count=1 -skip "TestSharedMembershipCensusIsClosedWorldAndNonVacuous" -coverprofile=coverage.out >/dev/null && go tool cover -func=coverage.out | tail -1'` → exit 0, stdout `total:	(statements)	75.2%` (cut floor 74.9%, not regressed).
- AC11 — `bash -c 'test -f apps/core/internal/authz/refresh_exchange.go && ! grep -qE "(IsRevoked|Revoke)\([^)]*(raw|fingerprint|fp)" apps/core/internal/authz/mint.go && echo NO_FINGERPRINT_DENYLIST_OK'` → exit 0, stdout `NO_FINGERPRINT_DENYLIST_OK`.
- AC12 — `bash -c 'test -f apps/core/internal/authz/refresh_exchange.go && grep -Fq "ExchangeAssertion" apps/core/internal/authz/refresh_exchange.go && echo ROTATION_VIA_EXCHANGE_ASSERTION_OK'` → exit 0, stdout `ROTATION_VIA_EXCHANGE_ASSERTION_OK`.

Additional gates executed here: `cd apps/core && go vet ./internal/authz/` → exit 0; `gofmt -l` over all five touched Go paths → exit 0, no output; `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`. Full-scoped `-v` suite: `go test ./internal/authz/ -count=1 -skip "TestSharedMembershipCensusIsClosedWorldAndNonVacuous"` → exit 0 with all seven pinned subtest labels passing and no `--- FAIL`.

Implementation decisions made at delivery (no existing row is rewritten): the `sid` sentinel is enforced inside `ValidateClaims`, and `MintClaims`/`mintClaimsTransit` fill a fresh opaque sid through `toJWT` when a legacy caller leaves it blank — otherwise the existing non-session mints could not validate. The refresh branch is reached through `ExchangeConfig.RefreshExchange` on `ExchangeAssertion`; `ExchangeAssertionRefresh` is a return-shape adapter over that one seam, not a second mint. Rotation pins the incoming sid on both new tokens via new `MintConfig.SID`/`JTI`/`RefreshFamilyID` carriers (not lifetime overrides), and the in-memory `RefreshFamilyTracker` is the seam TKT-416b's durable adapter will replace. The denylist stores digests of sid, so no raw session id or token is kept at rest. Server-side middleware wiring of `SessionRevoked` and the durable store remain owned by the consuming children.

- Evidence: COMPOSED_416A_OK 1b1f6b3d4

## Audit (QA result + close-out, binding on new tickets)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-29 | backend-testing | QA gate: `go test ./internal/authz/ -count=1 -skip 'TestSharedMembershipCensusIsClosedWorldAndNonVacuous' -coverprofile=apps/core/tmp/tkt-416a-coverage-skip.out` | exit 0; total 75.2% (new logic 66.7–100%, clears 60%); 8 pinned labels PASS, zero FAIL; sole unskipped FAIL is the ticket-documented infra census test (out of scope) |
| 2026-11-29 | backend-qa | Static gate: `go build ./...` + `go vet ./...` + `gofmt -l <5 touched files>` + scoped `go tool staticcheck -checks SA1019 ./internal/authz/...` (apps/core) | exit 0 on all; gofmt empty; scoped SA1019 zero; corpus SA1019 hit at internal/provisional/imports_test.go:24 is in untouched code, disclosed as follow-up |
| 2026-11-29 | backend-lead | **Code review (QA stage) — grade A** | Independent lead review, 3/3 preconditions PASS; A Quality A, B Pragmatic A, C Secure A (sid deny absent/blank/malformed, sid-keyed denylist only, family revocation proven), D Production-grade A (hermetic seam + prod Core path; durable adapter scoped to 416b), E Testability A (8 pinned PASS, 75.2%), F Goal/Scope A (AC9 close-evidence legitimately owed at review), G Hygiene A (scoped SA1019 zero). No symptom patch. |
| 2026-11-29 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | exit 0; REGRESSION=0, HISTORICAL-DISCLOSED=308; supporting gates green except foreign TKT-353 (architect) scope-clarity finding, out of 416a scope |
| 2026-11-29 | backend-lead | Close verdict — TKT-416a done; implementation commit `1b1f6b3d4a67077d40204ac8625e8a9426fc1782` + this close commit, both `Refs: TKT-416a` | ACs 12/12 ticked; all 12 bars re-run exit 0; QA + grade-A review + doc-integrity cited; Status open → done; composed evidence line carries implementation SHA because a close commit cannot embed its own SHA |

## Files touched (TKT-416a)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-416a-sid-claim-and-refresh-rotation.md | 2026-11-29 | <short SHA> |
| apps/core/internal/authz/claims.go | 2026-11-29 | <short SHA> |
| apps/core/internal/authz/mint.go | 2026-11-29 | <short SHA> |
| apps/core/internal/authz/refresh_exchange.go | 2026-11-29 | <short SHA> |
| apps/core/internal/authz/sid_session_test.go | 2026-11-29 | <short SHA> |
| apps/core/internal/authz/refresh_exchange_test.go | 2026-11-29 | <short SHA> |

## Risks / open questions

- **TTL numbers BLOCKED by both owners.** No access-JWT lifetime or remembered-refresh value is pinned; [TKT-239](TKT-239-jwt-validator-rotation-rehearsal.md) and [TKT-243](TKT-243-enrollment-revocation-sizing.md) are the evidence prerequisites and a lettered ADR-017 sibling (architect-authored, reviewed, user-accepted) is the ratification vehicle. Production remembered configuration is forbidden until then.
- **ADR-023 Valkey promotion.** This child holds no cache key; a Valkey session cache needs all four ADR-023 conditions and a lettered amendment first.
- **Formal SESSION timing pin.** Family-revocation propagation is not a number here; 416b owns the bridge and its ordering proof.
- **TLS transport auth (ADR-042).** Hermetic tests only; no non-local deployment.
- **Store seam dependency.** The revocation state is consumed through an interface; 416b owns the durable adapter, so a hermetic fake must cover every AC here before any venue exists.
- **Dispatch.** Pre-flight is owed before any dev lane starts; this cut changes no status beyond `draft`.
