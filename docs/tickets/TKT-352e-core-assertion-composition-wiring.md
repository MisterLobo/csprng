<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-352e — Core composition-root wiring of the tenant-assertion seam (JourneyGRPCServer)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** general
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); (pending) implementer; (pending) testing; (pending) security (QA static); (pending) backend-lead (QA code review — touches tenant the authz gate wiring, full floor); (pending) backend-lead (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-352](TKT-352-tenant-admin-enforcement-carrier-build.md) — parent tracks the close bar; this child lands the prod composition-root wiring TKT-352b explicitly deferred to "the parent's composition-root slice".
- **Linked siblings:** TKT-352a (ops mint — live at venue, verified green), TKT-352b (core authz code — landed but wired ONLY in tests), TKT-352d (wire-contract fix — closed/done).

## Goal

`JourneyGRPCServer` in the production composition root registers with the four `TenantAssertion*` seams wired, so that a signed-in tenant-admin journey RPC (valid `x-tenant-assertion`, minted by ops per D3) reaches `tenantAssertionGate` and — when the invitee holds an ACTIVE `b2.org_admin` membership — is authorized against the **production** Bun/Transit stores instead of failing closed `codes.Unavailable`. The venue-observable close bar: `GET /v1/tenants/ggwp` returns **200 with `TenantDetail` JSON** for the accepted probe admin; `/settings/tenant?slug=ggwp` renders live data; the generic-denial honesty (`404`-shaped byte-identical to unknown-slug on mismatch) is preserved unchanged for mismatch cases.

## Background / context

TKT-352b landed the assertion verifier (`ValidateTenantSession`), the membership gate (`tenantAssertionGate` — tid compare, slug-echo ordinal compare, blind-index email→anchor resolution, channel-scoped active `b2.org_admin` membership read) and the nine named integration-test bars — all green at the test layer. Its decision log (2026-11-12) records: **"Production composition-root wiring of the four `TenantAssertion*` seams is NOT in this slice and fails closed (`codes.Unavailable`) in any nil-wired deployment."** That parent composition-root slice was never cut. Production registers the server without any of the four seams:

- `apps/core/internal/server/server.go:1412` (`tenantv1.RegisterTenantJourneyServiceServer`) sets only `Svc`, `Bootstrap`, `Audit`, `PendingDB`, `AcceptInviteFn`, `DeclineInviteFn`.

Venue evidence (dev venue, 2026-11-12 ~12:44 and post-bounce): `GET /v1/tenants/ggwp` → `503 upstream_unavailable` — ops correctly mints, core gate fails closed (silent Unavailable, no core-side logs), the interim page renders the error honestly. The failure is fail-closed ON PURPOSE, and the fix is composition, not logic: every object the gate needs already exists in the production share.

## Scope

- In scope:
  - `apps/core/internal/server/server.go` — at the composition root, after `enrollWire` resolution (~`:1348-1375`) and before the journey registration (`:1412`), build and set on `JourneyGRPCServer`:
    1. `TenantAssertionDirectory: tenantDir` — the SAME `authz.TenantDirectory` (`NewBunTenantDirectory(bunDBHandle)` at `:1162`) the rest of the service resolves tenants from. One directory per process, consistent with TKT-291/ADR-005.
    2. `TenantAssertionIndexer: enrollWire.BlindIndex` — the production Transit HMAC seam built by `newBlindIndexer()` inside `newEnrollmentWiring` (`enrollment_wiring.go:230`), type `authz.BlindIndexer` (`BlindIndexEmailLookup`). If `enrollWire` or `BlindIndex` is nil, leave `TenantAssertionIndexer` nil — the gate stays fail-closed (exactly the nil-wired posture, now by explicit choice and recorded as a deployment state, never a partial wire).
    3. `TenantAssertionAnchors: castRepo` — `*authz.BunMembershipRepository` from `repo` (`deps.MembershipRepository` or `NewBunMembershipRepository(db)`), assigned via the guarded type-assert `if bunRepo, ok := repo.(*authz.BunMembershipRepository); ok {` (precedent: `enrollment_wiring.go:257`); otherwise nil (fail-closed).
    4. `TenantAssertionRoles` — the production `*authz.BunTenantIdentityStore` built by `newTenantIdentityStore(db)` (reached via `enrollWire.Deps.TenantIdent`), bound through the **checked interface assertion** `enrollWire.Deps.TenantIdent.(authz.TenantRolesByUserIDStore)` with a fail-closed else-warn (the source field is statically typed `TenantIdentityStore`, which does not declare `TenantRolesByUserID` — verified). If the store is nil or the assertion fails, leave the field nil (fail-closed). See the Implementation-details snippet and the 2026-11-12 decision-log row.
    - Registration hunk updated to include the four fields. Nothing else in the file changes. No signature changes anywhere; no new types; **no new dependency**; no tests added beyond those listed.
    - Per-seam posture (discipline pin): any single seam unavailable ⇒ that field stays nil ⇒ the gate's own all-four-nil check denies `Unavailable` — **all-or-silent, never partially-liveness-wired**. The composition-root posture remains fail-closed on every missing leg; nothing boot-fails; nothing serves a half-checked gate.
  - `apps/core/internal/server/tenant_session_integration_test.go` — NO edits. The injected-fakes integration suite stands as-is. (The production composition itself is verified by the venue, not by unit seams.)
  - Decision-log row: record the wiring + the venue run on this ticket.
- Out of scope / non-goals:
  - `apps/ops/**`, `apps/admin/**`, `apps/core/internal/server/journey_grpc.go` (gate logic itself — landed, grade A), `internal/authz/*` (verifier/gate code — landed), schema/migrations, `BunTenantIdentityStore` changes.
  - The default-deny posture for ALL four-nil states — unchanged.
  - The accept ceremony, ops mint code — untouched.
  - Prod/k8s templating of the wiring (dev venue only; prod inherits the same composition root and needs no config delta — the wiring is not config-gated).

## Reproduction / verification target

Venue replay (after compose lands and the venue rebuilds `./tmp/core` on file change — user owns the bounce):

- `GET http://localhost:8083/v1/tenants/ggwp` with a valid accept-ceremony tenant session (current browser tab, invite already consumed at 12:44) → **200** with the `TenantDetail` JSON; `/settings/tenant?slug=ggwp` renders live data.

## Implementation details

Concrete steps for the implementer (sufficient to implement without inventing contract decisions):

1. Open `apps/core/internal/server/server.go`. Locate `enrollWire := deps.Enrollment` (`:1348`) and the journey registration call (`:1412`). The new code is a small block between them.
2. After the `enrollWire != nil` block (i.e. after the `if enrollWire != nil {` block closes (`server.go:1375`), before the `signalv1.RegisterOpaqueRecordServiceServer` line — exact placement in the same scope where `tenantDir`, `enrollWire`, `repo` are all in scope and any block-scoped nil-checks like `dbErr` do not leak), build the four wirings:
```go
// TKT-352e / ADR-041 D3: the production composition-root wiring of the
// tenant-assertion carrier seams (deferred by TKT-352b, row 2026-11-12).
// All four or none are set; the journey gate is fail-closed (Unavailable)
// on any nil leg, so this stays an all-or-silent deployment state rather
// than a partially-wired gate.
var tenantAssertionDirectory authz.TenantDirectory
if tenantDir != nil {
    tenantAssertionDirectory = tenantDir
}
var tenantAssertionIndexer authz.BlindIndexer
if enrollWire != nil && enrollWire.BlindIndex != nil {
    tenantAssertionIndexer = enrollWire.BlindIndex
}
var tenantAssertionAnchors authz.BlindIndexUserResolver
if bunRepo, ok := repo.(*authz.BunMembershipRepository); ok {
    tenantAssertionAnchors = bunRepo
} else {
    log.Warn("server: membership repository is not the Bun production store; tenant assertion gate anchors stay unwired (fails closed Unavailable, by design)")
}
var tenantAssertionRoles authz.TenantRolesByUserIDStore
if enrollWire != nil && enrollWire.Deps.TenantIdent != nil {
    if roles, ok := enrollWire.Deps.TenantIdent.(authz.TenantRolesByUserIDStore); ok {
        tenantAssertionRoles = roles
    } else {
        log.Warn("server: tenant identity store does not implement the assertion roles read; tenant assertion gate roles stay unwired (fails closed Unavailable, by design)")
    }
}
```
3. Update the `JourneyGRPCServer{...}` registration at `:1412` to append the four fields:
```go
tenantv1.RegisterTenantJourneyServiceServer(grpcServer, &JourneyGRPCServer{Svc: journeySvc, Bootstrap: authSvc.Bootstrap, Audit: deps.PlatformAudit, PendingDB: bunDBHandle, AcceptInviteFn: acceptInviteFn, DeclineInviteFn: declineInviteFn,
	TenantAssertionDirectory: tenantAssertionDirectory,
	TenantAssertionIndexer:   tenantAssertionIndexer,
	TenantAssertionAnchors:   tenantAssertionAnchors,
	TenantAssertionRoles:     tenantAssertionRoles})
```
4. `go build ./cmd/core` clean (watch mode rebuilds the venue off the file change — a compile break here wedges the venue: the build MUST pass before the file is saved into the tree).
5. `go vet ./internal/server` clean (no new diagnostics vs HEAD).
6. `go test ./internal/server -count=1` — no NEW failures vs HEAD (the 5 known pre-existing failures may stand; none are touched; the nine pinned assertion cases and the full package suite must be green save the known-accepted count).
7. Commit narrow — `apps/core/internal/server/server.go` only (single logical change), author's own `git add <file>` after reviewing the hunk — the `Test` file is untouched.
8. Session log append for this path per COVERAGE; ticket status → `qa` on lands; code review by backend-lead (full floor: tenant-isolation wiring); then `gate-doc-integrity.mjs`; then venue replay by user bounce; then `## Verification` filled and ticket → `done`.

## Acceptance criteria

- [ ] AC1 — `go build ./cmd/core` clean (0 errors/warnings in touched path). Pass bar: build exit 0.
- [ ] AC2 — `go vet ./internal/server` clean vs HEAD (no new diagnostics). Pass bar: `go vet` exit 0 on the package.
- [ ] AC3 — `go test ./internal/server -count=1` — no new failures vs HEAD baseline (5 known pre-existing are tolerated; the nine pinned tenant-assertion cases stay green). Pass bar: baseline holds, pinned cases green.
- [ ] AC4 — Production wiring verified end-to-end at the venue: after the venue rebuild, `GET /v1/tenants/ggwp` for the probe admin renders live `TenantDetail` (network log + HTTP 200 + screenshot); a mismatch-slug GET cross-checked once more at the venue (byte-identical 404 vs unknown-slug). If the 12:44 probe session is no longer valid when the replay runs, mint a fresh probe invite (`cmd/admin b1 send-invite --tenant-slug ggwp --email journey-probe@example.com --app-base-url http://ggwp.csprng.io:3002`), run the accept ceremony fresh, and replay — a session-expired replay failure is an AC4 failure, not a wiring verdict. Evidence files on THIS ticket's `## Verification` (cross-filed to TKT-352's `## Verification` in addition, not instead). Pass bar: filed evidence; the settings page renders live data without any 5xx.
- [ ] AC5 — Code review (backend-lead, tenant-isolation wiring ⇒ full floor) at **grade A or better**; `gate-doc-integrity.mjs` exits 0.

## Plan

1. Cut `draft`; promotion pre-flight (two read-only lanes) — both lanes get the same binding context (this ticket, TKT-352b's wiring decision-log row, `server.go`, `enrollment_wiring.go`); fix→ACCEPT.
2. Promote to `open` on dual ACCEPT; dispatch an implementation lane (Go); venue replay files AC4; close per the ticket path.
3. Update the parent child map + index row + session log in the same pass.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | The wiring ships as composition at one registration site; zero new domain logic | Every needed production store already exists: `tenantDir` (BunTenantDirectory), `enrollWire.BlindIndex` (Transit HMAC), `repo` (`NewBunMembershipRepository`), `enrollWire.Deps.TenantIdent` (BunTenantIdentityStore). The gate itself landed grade A; the failure mode is exactly the nil-wiring branch TKT-352b logged "fails closed Unavailable, by design"; composition-only is the smallest honest closure | Rewiring/happy-path logic inside the gate (rejected: logic landed, review-grade A); wiring optional flags/env switches (rejected: a second state for one gate; this is production reality, not config); all-or-nothing atomic check elsewhere (rejected: the gate's own nil-set does the same job and is pinned) |
| 2026-11-12 | Per-seam fail-closed kept exact | Any leg unavailable ⇒ field stays nil ⇒ gate remains fail-closed; the deployment cannot silently serve a half-wired authorization | Panic/boot-fail on a missing seam (rejected: kills boots on data-plane wobble; the design pins fail-closed-not-fail-fast here); refuse to register the journey server entirely (rejected: breaks the operator leg) |
| 2026-11-12 | Reuse `tenantDir`/`enrollWire.BlindIndex` rather than construct fresh | One tenant directory per process — every tenant-scoped consumer already reads `tenantDir`; new directories add no security and extra pools | Standalone fresh pools/clients for the gate (rejected: over-engineering; two directories in one process can disagree under migration) |
| 2026-11-12 | Roles leg binds through a checked interface assertion (`enrollWire.Deps.TenantIdent.(authz.TenantRolesByUserIDStore)`), never a static interface assignment | `authz.EnrollmentDeps.TenantIdent` is statically typed `TenantIdentityStore`, which does not declare `TenantRolesByUserID` (`go doc ...TenantIdentityStore | grep TenantRolesByUserID` exits absent); the concrete `*BunTenantIdentityStore` does implement it at `tenant_identity_bun.go:695`. The checked assertion admits production AND hermetic injected fakes (matching the `repo` leg discipline); on any miss the field stays nil and the gate denies `Unavailable` — posture preserved | Static assignment (rejected: does not compile — the security lane caught it at pre-flight, B− hold); concrete `*authz.BunTenantIdentityStore` assertion (acceptable, but excludes hermetic overrides; noted, not used) |

## Files touched

`apps/core/internal/server/server.go`, this ticket, `docs/tickets/README.md`, `docs/tickets/TKT-352-tenant-admin-enforcement-carrier-build.md` (child map + decision log), `docs/sessions/2026-11-12.md`.

## Verification

To be filled per AC4 — venue replay after the venue rebuild with the wiring in place.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | Parent composition-root slice cut after the venue 503 (tree-guaranteed nil-seam fail-closed, consistent with the observed 503 — the venue log class was never captured) to the nil-wired seam set in production registration (`server.go:1412`); pre-flight owed before promotion. |
| 2026-11-12 | Promotion pre-flight — security (lane) | pass 1 REQUEST-CHANGES (B−; one fix of four) → pass 2/3 ACCEPT (roles-leg checked-assertion fix `4f5cbe7d`, Scope-item-4 line self-contained at `3998260c`; compile risk verified gone against the tree) | — | Findings recorded; composition-only posture binding |
| 2026-11-12 | Promotion pre-flight — backend-lead (lane) | ACCEPT (B+; four docs findings, all applied `3998260c`) | — | ACs mechanically checkable; gate PASS-WITH-FINDINGS; no From-scratch review else |
| 2026-11-12 | Promote draft → open | architect | — | — | Dual ACCEPT; dispatch queued for `general` implementer (Go), per pin |
| 2026-11-12 | QA-stage code review (backend-lead) | backend-lead | PASS — grade A | 33e95690 | Seven-criteria review (A/B/C/D/E/F/G all A). Preconditions green: server.go clean at review; commit touches only apps/core/internal/server/server.go (32+/1−); `Refs: TKT-352e`; `go build ./cmd/core` exit 0; `go vet ./internal/server` exit 0; gofmt clean; `go test -count=1` fail set = exactly the 5 known pre-existing names; nine pinned assertion bars green. Comment block + both static warns byte-identical to ticket pins; per-seam fail-closed verified end-to-end (nil directory/indexer/anchors/roles ⇒ gate denies Unavailable at journey_grpc.go:385 before any Svc call); no env/secret/PII in the new logs. AC4 venue replay NOT feigned — user-owned, pending. |
| 2026-11-12 | AC4 red for class (b) (verifier-config refusal, e.g. foreign CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER) or class (c) (membership store error) produces the identical 503 without ever exercising the Gate success path — recorded here as a decision the implementer and closer must honor | The nil-gate Unavailable (class a) is fail-closed by the wiring itself; class (b)/(c) is pre-existing behavior unchanged by this ticket and untestable until the venue replay. AC4 files the exact class with evidence; closure pauses and a bounded follow-up step is required — the ticket never yields to closure on a red venue bar | Replay failure = reattempt loop (rejected: an unverified AC4 can never masquerade as done); widen the gate to report class distinctions (rejected: gate is landed grade A and byte-frozen by pin) |
