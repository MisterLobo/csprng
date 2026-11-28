<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-416a — `sid` claim, `sid` denylist and `jti` family-reuse revocation (lettered child of TKT-416)

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security
- **Status:** draft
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
- **R7 — Composed evidence.** This child owns exactly one token, `COMPOSED_416A_OK`, pasted into its `## Verification` at close. Supersedes: none.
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
- Move the denylist key from the device fingerprint to `sid`; the fingerprint may remain as an informational audit hint but is never read by an authorization predicate.
- Add a refresh-exchange mode to `AuthService.ExchangeAssertion` in a new `apps/core/internal/authz/refresh_exchange.go`: the mode verifies the presented refresh token, enforces single-use `jti`, mints the rotated pair, and on reuse marks the whole `refresh_family_id` revoked. No new proto message or RPC is added anywhere under `proto/`.
- The new table-driven tests live in `apps/core/internal/authz/sid_session_test.go` and `apps/core/internal/authz/refresh_exchange_test.go`, with pinned subtest case labels `sid_absent`, `sid_blank`, `sid_malformed`, `sid_valid`, `jti_single_use`, `jti_reuse_revokes_family` and `revoked_sid_denied`; the bars assert those labels actually ran and passed, so a skipped or absent case cannot pass silently.
- `MintConfig.TTL` stays the only lifetime override; `refresh_exchange.go` contains no duration literal and never reads `remember`.

## Plan

1. Add the `sid` claim and sentinel with negative cases; then re-key the denylist.
2. Add the `ExchangeAssertion` refresh-exchange mode, single-use `jti`, family revocation and `TestRefreshReuseRevokesChain`.
3. Run the scoped suite, static gate and negative greps; paste evidence into `## Verification`.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit. Append `COMPOSED_416A_OK` to `tmp/tkt-416a/composed-evidence.txt` and to `## Verification` before close.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Extend `AuthService.ExchangeAssertion` with a refresh-exchange mode rather than add a `RefreshSession` RPC. | [ADR-017b D8](../adr/ADR-017b-remembered-session-continuity.md#decision) rules this seam; a second mint contract and wire surface buys nothing over the existing one and would need a new proto surface. | **New `RefreshSession` RPC** (rejected: ADR explicitly rejects it). **Gateway-side rotation** (rejected: ADR-017 §0 makes Gateway proxy-only). |
| 2026-11-29 | Deny on a missing, blank or malformed `sid` with one sentinel instead of falling back to fingerprint revocation. | The ADR's fail-closed carrier requires a session-scoped path to refuse rather than treat the token as session-less; fingerprints are unstable and non-authoritative. | **Fingerprint fallback** (rejected: D5 forbids IP/UA/fingerprint as authorization input). **Treat absent `sid` as legacy and allow** (rejected: fail-open). |
| 2026-11-29 | Keep `MintConfig.TTL` as the only override and add no duration literal. | Both owners BLOCKED the OPEN ADR-017 §3/§7 lifetime values; a test fake needs no number. | **Use `InterimAccessTTL` as the remembered value** (rejected: interim fallback only, not an override seam). **Pin 15min/24h from `caching.md:23`** (rejected: non-binding and contradicted by code). |
| 2026-11-29 | Assert pinned subtest labels rather than inventing Go test function names beyond the ADR-named `TestRefreshReuseRevokesChain`. | The ADR names one required test; other cases need an executable carrier without fabricating an upstream test that does not exist. Subtest labels are byte-checkable and owned by this ticket. | **Invent further named tests** (rejected: no named carrier in the ADR). **Eyeball review of the deny branches** (rejected: not a mechanical bar). |

## Acceptance criteria

- [ ] **AC1 — `sid` is present on minted access JWTs and validated on session-scoped paths. (R1)** Pass bar: `bash -c 'grep -Fq "sid" apps/core/internal/authz/claims.go && grep -Fq "ErrSessionSIDMissing" apps/core/internal/authz/claims.go && cd apps/core && go test ./internal/authz/ -count=1 -v 2>&1 | grep -c -- "--- PASS: .*sid_valid"' ` → exit 0 with stdout at least `1` (a skipped or absent case prints `0` and fails).
- [ ] **AC2 — Missing, blank and malformed `sid` each deny. (R1)** Pass bar: `bash -c 'cd apps/core && go test ./internal/authz/ -count=1 -v 2>&1 | awk "/sid_absent/{a=1} /sid_blank/{b=1} /sid_malformed/{c=1} /--- FAIL/{exit 1} END{exit !(a&&b&&c)}"'` → exit 0 with stdout empty; any absent label or any failing case exits 1.
- [ ] **AC3 — `TestRefreshReuseRevokesChain` exists and passes against the `ExchangeAssertion` refresh mode. (R3, R4)** Pass bar: `bash -c 'grep -Fq "TestRefreshReuseRevokesChain" apps/core/internal/authz/refresh_exchange_test.go && cd apps/core && go test ./internal/authz/ -run "^TestRefreshReuseRevokesChain$" -count=1 -v 2>&1 | grep -c "^--- PASS: TestRefreshReuseRevokesChain"' ` → exit 0 with stdout `1`.
- [ ] **AC4 — A revoked `sid` is denied on the next request. (R1, R2)** Pass bar: `bash -c 'cd apps/core && go test ./internal/authz/ -count=1 -v 2>&1 | grep -c -- "--- PASS: .*revoked_sid_denied"'` → exit 0 with stdout at least `1`.
- [ ] **AC5 — Single-use `jti` with family-wide revocation is exercised. (R3)** Pass bar: `bash -c 'cd apps/core && go test ./internal/authz/ -count=1 -v 2>&1 | awk "/jti_single_use/{a=1} /jti_reuse_revokes_family/{b=1} END{exit !(a&&b)}"'` → exit 0 with stdout empty.
- [ ] **AC6 — No `RefreshSession` RPC or second mint contract. (R4)** Pass bar: `bash -c '! grep -rni "RefreshSession" proto/ apps/core/internal/server/ --include="*.proto" --include="*.go" && echo NO_NEW_RPC'` → exit 0, stdout `NO_NEW_RPC`.
- [ ] **AC7 — `MintConfig.TTL` is the only lifetime seam; no numeric duration or `remember` in Core mint. (R5)** Pass bar: `bash -c 'test -f apps/core/internal/authz/refresh_exchange.go && grep -Fq "MintConfig.TTL" apps/core/internal/authz/mint.go && ! grep -qE "time\.(Hour|Minute|Second)|remember" apps/core/internal/authz/refresh_exchange.go && echo TTL_SEAM_OK'` → exit 0, stdout `TTL_SEAM_OK`.
- [ ] **AC8 — No fingerprint, IP or user-agent authorization input and no token/PII in logs. (R6)** Pass bar: `bash -c '! grep -rniE "UserAgent\(\)|RemoteAddr|fingerprint" apps/core/internal/authz/refresh_exchange.go apps/core/internal/authz/sid_session_test.go && echo NO_DEVICE_AUTHZ'` → exit 0, stdout `NO_DEVICE_AUTHZ`.
- [ ] **AC9 — Composed evidence token is pasted at close. (R7)** Pass bar: after AC1–AC8 are green, append the literal `COMPOSED_416A_OK` to `tmp/tkt-416a/composed-evidence.txt` and to this ticket's `## Verification`, then run `bash -c 'awk "/^## Verification/{v=1;next} /^## /{v=0} v" docs/tickets/TKT-416a-sid-claim-and-refresh-rotation.md | grep -Fq COMPOSED_416A_OK && echo TOKEN_416A_PRESENT'` → exit 0, stdout `TOKEN_416A_PRESENT`. At cut the token is absent — RED by design; no box is ticked by this cut.
- [ ] **AC10 — Scoped Go gates are green. (R8)** Pass bar: `bash -c 'cd apps/core && go vet ./internal/authz/ && go test ./internal/authz/ -count=1 -coverprofile=coverage.out >/dev/null && go tool cover -func=coverage.out | tail -1'` → exit 0 with a total line showing ≥60% statement coverage for `internal/authz`.

## Verification

Commands run and their evidence. Nothing is green at cut; every row is owed at close.

| AC | Owner | Command | Owed evidence at close |
| -- | ----- | ------- | ---------------------- |
| AC1–AC8 | backend-qa | the exact bars in the AC lines | exit + stdout pasted verbatim, including the `--- PASS` label counts |
| AC9 | backend-auth | section-scoped `COMPOSED_416A_OK` grep | exit 0, stdout `TOKEN_416A_PRESENT` |
| AC10 | backend-qa / backend-lead | `go vet` + coverage run | exit 0, total coverage line ≥60% |
| Static + review | backend-lead | `go build ./...`, `go vet ./...`, `go tool staticcheck -checks SA1019 ./...`, code review | exit 0; grade `A`/`A+` with seven criteria in `## Audit` |

## Audit (QA result + close-out, binding on new tickets)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-416a)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-416a-sid-claim-and-refresh-rotation.md | 2026-11-29 | <short SHA> |

## Risks / open questions

- **TTL numbers BLOCKED by both owners.** No access-JWT lifetime or remembered-refresh value is pinned; [TKT-239](TKT-239-jwt-validator-rotation-rehearsal.md) and [TKT-243](TKT-243-enrollment-revocation-sizing.md) are the evidence prerequisites and a lettered ADR-017 sibling (architect-authored, reviewed, user-accepted) is the ratification vehicle. Production remembered configuration is forbidden until then.
- **ADR-023 Valkey promotion.** This child holds no cache key; a Valkey session cache needs all four ADR-023 conditions and a lettered amendment first.
- **Formal SESSION timing pin.** Family-revocation propagation is not a number here; 416b owns the bridge and its ordering proof.
- **TLS transport auth (ADR-042).** Hermetic tests only; no non-local deployment.
- **Store seam dependency.** The revocation state is consumed through an interface; 416b owns the durable adapter, so a hermetic fake must cover every AC here before any venue exists.
- **Dispatch.** Pre-flight is owed before any dev lane starts; this cut changes no status beyond `draft`.
