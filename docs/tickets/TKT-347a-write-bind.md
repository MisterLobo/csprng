<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-347a — Universal derivation on the write path (child of TKT-347)

> Child of [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md) — the universal-derivation ruling recorded in its Decision log on 2026-11-10.
>
> **RE-SCOPED BY ADDITION (2026-11-24, user ruling).** TKT-396 landed the signed-capability token authority for the auto-release/provider enrollment. 347a's original blind-tag-sha derivation in `enrollment.go` is SUPERSEDED for that path. This ticket now owns only the remaining universal-derivation residual — the plain `/auth/register` consumer with no capability — and the write-bind policy for both paths. Decision log and 2026-11-10 close evidence preserved byte-identically; AC bars and citations re-pinned; the re-scope is recorded in the Decision log by addition.

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, authz, crypto
- **Status:** open
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`

## Goal

After this ticket, every **plain C-side `/auth/register` consumer enrollment** (no capability token) binds its tenant-local user id to the single-sourced sha derivation `DeriveAutoReleaseUserID(tenant, blindTag)` for `c.consumer`; the auto-release/provider path keeps TKT-396's **landed signed-capability authority unchanged** (`cap.UserID` overrides the anchor derivation for an ident-only write). The derivation is reached through a helper OUTSIDE `enrollment.go`, so `enrollment.go` carries zero `DeriveAutoReleaseUserID(` occurrences and TKT-396 AC19 stays green. `DeriveTenantUserID` no longer appears in `enrollment.go`; it survives only as the no-tag legacy fallback inside the helper and on the read/B2 paths owned by TKT-347b / TKT-352b. No audience gate, new derivation discipline, proto, wire or schema change is introduced.

## Background / context

All findings verified against HEAD on 2026-11-10 (see [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md) Background for the full trace); every `file:line` was re-verified at the 2026-11-24 re-scope HEAD (`5ee13d585eb83775929e10398b665da7ff08bbf9`) and corrected by addition in the table below.

- The auto-release writer (`apps/core/internal/providerjourney/auto_release.go:223`) derives the tenant-local id as `DeriveAutoReleaseUserID(tenantID, emailLookup)` (`auto_release.go:183-184` delegates to the single source at `apps/core/internal/authz/tenant_provider_identity.go:39-41`: `uuid.FromBytes(sha256(tenantID + "\x00" + emailLookup)[:16])`), and writes `users`/`memberships` (`c.independent`)/`providers`/`provider_activation_outbox` with no `ident` row and no anchor row; the conflict-tolerant `INSERT INTO users` is at `auto_release.go:86-88`.
- The enrollment ceremony derives `tenantUserID, err := DeriveTenantUserID(uid, ch)` at `apps/core/internal/authz/enrollment.go:1464` (`uuid.NewSHA1` over the namespace `tenant_identity.go:362` and `anchorID.String() + "|" + ch.ScopeKey()`, function `tenant_identity.go:429-437`). The anchor row is obtained via `GetOrCreateUser` (`enrollment.go:1326` / `:1404`; Bun implementation `enrollment_bun.go:216`, insert Exec `enrollment_bun.go:268`).
- TKT-396 landed the signed-capability authority in `enrollment.go`: the v5 derivation at `:1464` is overridden at `:1498` (`tenantUserID = cap.UserID`) when a valid, single-use capability is verified; the only write on that path is the ident row via `EnsureIdentOnly(ctx, ceremony)` at `:1539`, implemented by `tenant_identity_bun.go:1218` inside `ensureTenantIdentityTx` (`:1148`). `DeriveAutoReleaseUserID(` occurs **zero** times in `enrollment.go` (TKT-396 AC19 close guard).
- `ON CONFLICT (id) DO NOTHING` (`auto_release.go:88`, `tenant_identity_bun.go` insert SQL) cannot converge a v5 id with a sha id. Every NEW plain-consumer enrollment still binds the v5 id — the residual this ticket removes. The capability path no longer has that defect.
- The normalized `blindTag` is already computed in `Enroll` at `enrollment.go:1263-1272`; it is the sole derived input. A live indexer returning an empty tag fails closed at `enrollment.go:1268-1270` (`ErrEnrollmentUnavailable`); a nil indexer leaves `blindTag == ""` and keeps the legacy no-tag behavior (no third identity class — see Decision log 2026-11-24 "fail-closed" row).

**Corrected citation table (re-verified at the re-scope HEAD; prior numbers in this ticket's cut text are superseded by addition, not rewritten):**

| Subject | Current pin | Note |
| --- | --- | --- |
| v5 derivation call site | `enrollment.go:1464` | to be retired from `enrollment.go` by 347a |
| blindTag compute | `enrollment.go:1263-1272` | `var` at :1263, assign at :1272 |
| `GetOrCreateUser` | `enrollment.go:1326` / `:1404` | anchor routing-only |
| Bun anchor insert | `enrollment_bun.go:216` (func), `:268` (Exec), SQL `:62` | prior cut pin :236 is stale |
| auto-release derivation / call | `auto_release.go:183-184` / `:223` | SQL `:86-88` |
| `ensureTenantIdentityTx` / execs | `tenant_identity_bun.go:1148`; `:1218` (ident-only), `:1237` (user), `:1240` (ident), `:1243` (membership), `:1269` (party) | prior cut pins :1066/:1119-1154 are stale |
| v5 namespace / function | `tenant_identity.go:362` / `:429-437` | prior cut pin :355/:422-431 is stale |
| invite v5 site | `tenant_invite.go:436` | non-C-side; out of scope |
| B2 v5 site | `apps/core/internal/server/journey_grpc.go:536` | TKT-352b pin; out of scope |
| `apps/core/internal/journey/founder_seed.go` | **does not exist** | retired by TKT-377; the prior cut citation is withdrawn by addition |

The 2026-11-10 ruling (parent Decision log, "RULING — universal derivation for every C-side enrollment", owner user, choice A) remains the direction for the residual. Row A for provider intake and post-ruling consumer identities converge on ONE derivation; `ON CONFLICT` semantics are unchanged (`ident.user_id` UNIQUE gives first-ceremony-wins, protecting against double enroll).

Interlocks (record, do not resolve here): [TKT-348](TKT-348-sub-aad-binding-mismatch.md) owns the AAD-`sub` referent ruling; this ticket's write-path change does NOT repair the AAD binding and does not depend on it. [TKT-396](TKT-396-auto-release-enrollment-user-id.md) owns the signed-capability mechanism (its close evidence is preserved byte-identically); [TKT-347b](TKT-347b-read-fallback.md) owns the sha-first read fallback; [TKT-347c](TKT-347c-backfill.md) owns pre-existing-row backfill; [TKT-347d](TKT-347d-docs-residual-sync.md) owns docs/ADR sync.

## Scope

- In scope:
  - The plain `/auth/register` consumer binding: when `blindTag != ""`, bind the tenant-local user id to `DeriveAutoReleaseUserID(ch.TenantID.String(), blindTag)` through a helper OUTSIDE `enrollment.go`. The `users`, `ident`, memberships and `consumers` party-row writes inside `ensureTenantIdentityTx` keep their existing row CONTENT and roles; only the id value changes.
  - The write-bind policy statement covering BOTH paths: plain consumer = sha binding above; auto-release/provider = TKT-396's `cap.UserID` ident-only authority, untouched.
  - Hermetic verification tests in a NEW file `apps/core/internal/authz/enrollment_write_bind_test.go` (see `## Implementation details`).
  - The TKT-335 post-mint replacement (`ExchangeAssertion` post-mint step, `apps/core/internal/server/auth_grpc.go:223-247`; `claimsHaveProviderSideRole` gate) is left untouched unless a minimal reduction is possible; the decision and reason are recorded in the Decision log. Do NOT widen or re-scope it here.
- Out of scope / non-goals:
  - The signed-capability mechanism itself: TKT-396's `cap.UserID` override, `VerifyCapability`, `EnsureIdentOnly`, single-use codec/consumer and their close bars. 347a adds NO `DeriveAutoReleaseUserID(` call to `enrollment.go` and re-opens no TKT-396 bar.
  - The read/resolution path — [TKT-347b](TKT-347b-read-fallback.md) (closed, sha-first + v5 legacy fallback). Compile-level adjustments only.
  - Migration of pre-existing v5-bound rows — [TKT-347c](TKT-347c-backfill.md).
  - No wire/proto/contract change of any kind (no proto, gateway, or public API edit); no schema or migration path.
  - The B2 invite-acceptance ceremony (`tenant_invite.go:436`) and the org-admin membership read (`apps/core/internal/server/journey_grpc.go:536`, TKT-352b v5 pin) keep v5 — they are not C-side consumer audiences.
  - ADR edits and doc-comment sync — [TKT-347d](TKT-347d-docs-residual-sync.md). TKT-348's AAD referent — untouched.

### Scope boundary (interfaces consumed)

| Interface / ticket | This ticket owns | Other ticket owns |
| --- | --- | --- |
| `DeriveAutoReleaseUserID` single source (`tenant_provider_identity.go:39-41`) | Consuming it from the new helper outside `enrollment.go` | The derivation function itself stays byte-identical |
| `blindTag` computed in `Enroll` (`enrollment.go:1263-1272`) | Reading that value as the tag input; never plaintext email or a re-implemented indexer | `BlindIndexer.BlindIndexEmailLookup` behavior unchanged |
| `enrollment.go` ceremony | Removing the v5 call site from this file; passing `blindTag` to the helper | TKT-396's capability-adoption branch (`:1484-1498`) and `EnsureIdentOnly` (`:1539`) unchanged |
| New helper (outside `enrollment.go`) | Owning the sha call and the documented no-tag legacy fallback | Nothing — no other ticket consumes it |
| Read path (`TenantIdentityForEmailInChannel`, `ResolveRecordEmailInChannel`) | Nothing — compile-level adjustments only | TKT-347b |
| Pre-existing v5 rows | Nothing | TKT-347c (backfill migrator) |
| TKT-335 post-mint replacement | Reduce only if minimal, with a recorded reason | TKT-347b (legacy-belt decision) |

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. As an anonymous visitor on a fresh email, submit an empty-requirement provider intake on a tenant (e.g. `ggwp`): auto-release fires (`auto_release.go:223`) writing row A (`users.id = DeriveAutoReleaseUserID(tenant, email_lookup)`, a `c.independent` membership, a `providers` row, a `provider_activation_outbox` row). With TKT-396's capability wired, a wizard-completed enrollment adopts `cap.UserID` and writes only the ident row against row A (already fixed, out of scope here).
2. Complete a PLAIN `/auth/register` consumer enrollment with no capability token: the ceremony derives `tenantUserID, err := DeriveTenantUserID(uid, ch)` (`enrollment.go:1464`) and writes a v5-bound `users`/`ident`/`c.consumer` membership/`consumers` party row (`tenant_identity_bun.go:1237/1240/1243/1269`). This is the residual defect.
3. Inspect the tenant schema: for a human who went through intake and then a plain consumer enrollment, the v5 id diverges from the sha id the auto-release converged on. `ON CONFLICT (id)` can never converge them.

**Expected:** every NEW plain consumer binds ONE sha-derived id — `ident.user_id`, the `users` row, the `memberships` row and the `consumers` party row all carry `DeriveAutoReleaseUserID(tenant, blindTag)` — with the auto-release/provider path continuing to use TKT-396's signed-capability authority.

**Actual:** the plain consumer ceremony binds the v5 anchor-derived id (`DeriveTenantUserID(anchorID, ch)`); the sha derivation is never bound for it.

**Reproduces on:** dev stack, 2026-11-09 live trace (tenant `ggwp`) recorded on the parent; 347a residual re-verified at the 2026-11-24 re-scope HEAD `5ee13d585eb83775929e10398b665da7ff08bbf9`.

**The fix** — with `file:line`: replace the v5 derivation call in `apps/core/internal/authz/enrollment.go:1464` with a call to a helper defined OUTSIDE that file (pinned: `apps/core/internal/authz/enrollment_write_bind.go`) which computes `DeriveAutoReleaseUserID(ch.TenantID.String(), blindTag)` when `blindTag != ""` and keeps the v5 derivation only as the documented no-tag legacy fallback (no sha from an empty tag — no third identity class). Leave TKT-396's capability branch (`enrollment.go:1484-1498`) and `EnsureIdentOnly` (`:1539`) byte-identical; confirm `ensureTenantIdentityTx` (`tenant_identity_bun.go:1148`, inserts `:1237/1240/1243/1269`) writes every plain-consumer row with the bound id and unchanged role. Leave the read path untouched (347b). Because this sits on the auth/identity boundary, the full QA-stage code review applies regardless of line count. No implementation lands before the draft pre-flight loop accepts this ticket.

## Implementation details

- **Derivation source (single-sourced, unchanged):** `DeriveAutoReleaseUserID(tenantID, emailLookup string) uuid.UUID` at `apps/core/internal/authz/tenant_provider_identity.go:39-41` — sha256 over `tenantID + "\x00" + emailLookup`, first 16 bytes as the UUID. No second discipline, no proto/wire/schema change. The `emailLookup` argument is the normalized blind tag already computed at `enrollment.go:1263-1272`, never plaintext email.
- **Helper location and shape:** a new helper in `apps/core/internal/authz/enrollment_write_bind.go` (OUTSIDE `enrollment.go`) owns the only `DeriveAutoReleaseUserID(` call on the plain-consumer write path. `enrollment.go` therefore has `DeriveAutoReleaseUserID(` count 0 (TKT-396 AC19 stays green) and `DeriveTenantUserID(` count 0 (AC3). The helper takes `(uid, ch, blindTag)`; when `blindTag == ""` it returns the v5 derivation as the legacy no-tag fallback, so no sha is ever derived from an empty tag (no third identity class). A live indexer returning an empty tag already fails closed at `enrollment.go:1268-1270` and is unchanged.
- **Fail-closed / no third identity class (pinned contract):** (1) live indexer + empty tag → `ErrEnrollmentUnavailable` at `:1268-1270`, byte-identical; (2) nil indexer → `blindTag == ""` → helper returns the v5 id, i.e. the existing known class, with no sha-from-empty-tag and no new denial class; (3) no capability token → no capability branch, plain binder runs. The implementer must not invent a third derivation or a new error envelope.
- **Row identity contract:** for the PLAIN consumer path, `users` (`ON CONFLICT DO NOTHING` at `enrollment_bun.go:64`, unchanged — the column form `ON CONFLICT (id) DO NOTHING` is `auto_release.go:88`, a different path), `ident` (`ident.user_id` UNIQUE gives first-ceremony-wins), `memberships` (`c.consumer`) and the `consumers` party row all carry the bound id; no other column changes. This "four writes, one id" claim does **not** apply to the token path: TKT-396's signed-capability authority writes ONLY the ident row (`EnsureIdentOnly`, `enrollment.go:1539` → `tenant_identity_bun.go:1218`); no consumer membership, party row or second users row is created there. 347a does not modify that path.
- **Anchor read retained:** `GetOrCreateUser` (`enrollment.go:1326/1404`, `enrollment_bun.go:216/268`) still runs — the anchor is routing-only per ADR-025 §6 — and the anchor tag fill at `enrollment.go:1419-1424` is unchanged. Only which id the plain-consumer ceremony binds changes.
- **TKT-396 close evidence preserved byte-identically:** no edit to that ticket, its ACs, decision log or Audit rows. If any frozen TKT-396 guard is contradicted at a new HEAD (notably AC3's `grep -qF 'tenantUserID, err := DeriveTenantUserID(uid, ch)'`), this ticket records the supersession BY ADDITION in its Decision log; it never edits TKT-396. TKT-396 AC19's `DeriveAutoReleaseUserID(` count-0 and `EnsureIdentOnly` presence guards stay green by construction.
- **TKT-335 post-mint replacement:** leave `auth_grpc.go:223` untouched unless collapsing a sha-row branch is a minimal compiling change; if it is, record the reduction in the Decision log. Default is untouched (reason: the belt still covers pre-347c v5-resolved consumer-only rows, per TKT-347b's close ruling).
- **Interfaces consumed:** `TenantIdentityStore` / `BunTenantIdentityStore` (unchanged signatures); `BlindIndexer.BlindIndexEmailLookup` (existing capability, unchanged); `DeriveAutoReleaseUserID` (unchanged single source). Boundary halves: 347a owns ONLY the plain-consumer write id binding and the write-bind policy; TKT-396 owns the signed-capability mechanism; 347b owns every read/resolution behavior; 347c owns all data re-keying; 347d owns docs.
- **Failure semantics unchanged:** validation order, `ErrEnrollmentDenied` paths, and constant-time/indistinguishable miss behavior elsewhere in the ceremony are not modified.
- **Venue:** none required — hermetic tests are the bar. No cluster, venue, service or port is used by this ticket's verification.

## Prerequisites

- Promotion pre-flight loop (two read-only lanes, fix→re-review, max 10 passes) MUST run before this draft is dispatched. ACs are not tickable until it accepts.
- No live infra prerequisite: all bars are static/offline Go test runs or repository greps.

## Plan

1. **PM cut** (2026-11-10): file this ticket, mirror parent map/index/session, gates green, one atomic commit `Refs: TKT-347`. No code.
2. **Re-scope by addition** (2026-11-24, this slice): append the decision rows, re-pin every AC bar and citation, keep Status `draft` and all ACs unticked. No code, no other ticket, no README.
3. **Promotion pre-flight** on this draft (max 10 passes); pin final test names + pass counts; a failure is REQUESTED-CHANGES, not a dispatch.
4. **Implement** the plain-consumer binding change per `## Implementation details` (backend-dev); record the executed bar and the TKT-335 decision in the Decision log in the same change as the landing commit(s).
5. **Handoff** line appended to the parent subticket map in the same commit as this ticket's close evidence (next: TKT-347c — it needs 347b and 347a closed).
6. QA gate (owner: testing + QA agents + team lead): run the scoped suite with coverage (`cd apps/core && go test ./internal/authz/ ./internal/providerjourney/ ./internal/server/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), static analysis (`go vet ./internal/authz/ ./internal/providerjourney/ ./internal/server/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit` (full review mandatory: auth/identity derivation boundary).
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit`; flip `Status` and mirror the README index row in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Cut TKT-347a as the **write-path** child of TKT-347: flip the enrollment ceremony binding from `DeriveTenantUserID(anchor, ch)` to `DeriveAutoReleaseUserID(tenant, tag)` for the `c.consumer` and `c.independent` audiences; `DeriveTenantUserID` stops being called on the write path (legacy read fallback → TKT-347b; data migration → TKT-347c) | The parent's 2026-11-10 universal-derivation ruling (owner user, choice A) is binding direction, not an open question; the write path is where the duplicate-row class is BORN (row B), so it is the first implementation slice. One rule for both audiences under one derivation removes the class structurally for every new enrollment; row A and post-ruling consumers converge on the existing single-sourced `DeriveAutoReleaseUserID` — no new convergence key. Lettered child per the TKT-050/TKT-125 family convention (lettered children share the parent numeric ID; uniqueness gate excludes them by design); full QA-stage code review applies regardless of line count (auth/identity derivation boundary). | Implementing read+write in one ticket — rejected: the read path carries the indistinguishability/no-oracle bars and needs the primary auth-boundary security review as its own lane; one ticket = one lane, one close bar. Leaving the write path for after the read flip — rejected: order does not constrain CLOSE (either order works — the resolver reads correctly against rows written either way), but the write path is the smaller, independently gateable half and removes new duplicate rows immediately. Extending the ruling to the B2 invite ceremony — rejected: explicitly out of the ruling's "C-side enrollment" scope; converging B2 would fork a recorded anchor-anchored regime decision without a ruling. |
| 2026-11-24 | **User re-scope ruling (by addition):** TKT-396 landed the signed-capability token authority; 347a's blind-tag sha derivation in `enrollment.go` is SUPERSEDED for the auto-release/provider path. 347a now owns the remaining universal-derivation residual — the plain `/auth/register` consumer with no capability — plus the write-bind policy for both paths. | The user ruled on 2026-11-24 to re-scope 347a by addition. Verified at HEAD `5ee13d585`: `enrollment.go:1498` sets `tenantUserID = cap.UserID` for a verified capability, `:1539` calls `EnsureIdentOnly(ctx, ceremony)`, and `DeriveAutoReleaseUserID(` occurs 0 times in that file. Re-deriving sha on that path would duplicate a landed authority and re-open TKT-396's bars. The residual is real: a plain consumer still binds the v5 id at `:1464`. Splitting ownership keeps one lane per close bar and preserves TKT-396's byte-identical close evidence. | Re-opening TKT-396 or editing its ACs/decision log/Audit (rejected: landed history is append-only and owned by another ticket); dropping the residual and closing 347a as redundant (rejected: the plain consumer still diverges); adding a DeriveAutoReleaseUserID call to enrollment.go (rejected: breaks TKT-396 AC19's count-0 guard and creates a second authority). |
| 2026-11-24 | **Signed-capability authority + helper-outside-`enrollment.go` shape:** plain consumer binds `DeriveAutoReleaseUserID(tenant, blindTag)` through a helper outside `enrollment.go`; the helper owns the no-tag legacy v5 fallback; TKT-396's frozen `tenantUserID, err := DeriveTenantUserID(uid, ch)` guard is superseded BY ADDITION, not edited. | Verified: `DeriveAutoReleaseUserID(` count in `enrollment.go` = 0 (TKT-396 AC19 green) and `EnsureIdentOnly(ctx, ceremony)` present at `:1539`. A helper in `enrollment_write_bind.go` keeps AC19 green while giving the residual a single owned seam. AC3 is pinned to `enrollment.go` (`DeriveTenantUserID(` count 0); the helper's v5 call is the documented no-tag legacy fallback, not the universal derivation. The frozen TKT-396 AC3 presence guard is therefore contradicted at a new HEAD and is superseded by this row + the AC3 note — TKT-396 itself stays byte-identical. | Adding `DeriveAutoReleaseUserID` to `enrollment.go` (rejected: breaks TKT-396 AC19 count-0); re-deriving from plaintext email or a re-implemented indexer (rejected: PII at rest and a contract fork); an audience gate (rejected: the exact bug TKT-396 reverted — no audience gate); a new derivation discipline or proto/wire/schema change (rejected: out of scope and no implementer contract decision); rewriting TKT-396 (rejected: append-only, another ticket's scope). |
| 2026-11-24 | **Fail-closed / no-third-identity-class contract (pinned):** live indexer + empty tag → existing `ErrEnrollmentUnavailable` at `enrollment.go:1268-1270` unchanged; nil indexer → `blindTag == ""` → helper returns the v5 id as the legacy no-tag class; no sha is derived from an empty tag; no new denial envelope. | Verified: `newEnrollHarness` wires `repo.BlindIndex` but not `deps.BlindIndex`, so most hermetic Enroll tests run with no tag; refusing every no-tag enrollment would break the existing suite and add a denial class. Deriving `sha(tenant, "")` would create a third identity class nobody can look up. Keeping v5 as the helper's no-tag fallback preserves all existing behavior, introduces no third class, and leaves the universal (tag-present) path sha-bound. | Fail closed by refusing all no-tag enrollments (rejected: mass-regresses the hermetic suite and invents a new denial class); sha from an empty tag (rejected: third unlookupable identity class); a new error type (rejected: contract drift). |
| 2026-11-24 | **TKT-335 post-mint replacement: leave untouched unless minimal.** | Verified the `claimsHaveProviderSideRole` gate survives at `auth_grpc.go:223` per TKT-347b's close ruling as legacy coverage for pre-backfill v5-resolved consumer-only rows. A reduction here is permitted only if collapsing a sha-row branch is a minimal compiling change; otherwise it belongs to 347b/backfill. | Deleting the gate (rejected: strands the pre-347c population and breaks TKT-347b's pinned bar); widening it into a second resolver (rejected: contract drift and a second identity policy). |
| 2026-11-24 | **Whole 2026-11-24 fix set applied by addition:** all stale citations re-verified and re-pinned (`enrollment.go:1464/1263-1272/1326/1404`, `enrollment_bun.go:216/268`, `auto_release.go:183-184/223/86-88`, `tenant_identity_bun.go:1148/1218/1237/1240/1243/1269`, `tenant_identity.go:362/429-437`, `tenant_invite.go:436`, `journey_grpc.go:536`); `founder_seed.go` withdrawn (retired by TKT-377); AC1/AC2 final test names pinned with fail-closed pass-count guards and no `t.Run`; AC3–AC5/AC7 re-pinned to exact commands; AC4's five pre-existing suite failures disclosed, not asserted as 347a regressions; Files-touched header/placement normalized. | Every pre-flight finding was re-executed at the re-scope HEAD: both placeholder-name `go test -run` runs exit 0 with `no tests to run`, but the guarded bars print inner count 0 and exit 1; the three-package suite has exactly five `--- FAIL` lines (two unset `CSPRNG_RLS_TEST_DATABASE_URL`, one missing `csprng_rls_test` role, `TestNewJourneyServiceSettleTargetsServiceStore`, and `TestMintReadsResolvedIDMembershipsDigest` at `tenant_identity_email_shafirst_test.go:151`), so a whole-suite exit-0 bar is unsatisfiable — AC4 is scoped to a zero-non-allowlisted-FAIL guard instead. | Rewriting earlier rows (rejected: append-only); eyeball or exit-0-only bars (rejected: vacuous green); claiming the five failures are 347a regressions (rejected: they reproduce before any 347a change); touching another ticket or the README (rejected: ticket-scope discipline). |
| 2026-11-24 | Pass-2 fix 1 - AC1/AC2 PASS-count guards made meetable: dropped ONLY the trailing $ from the two grep -cE '^--- PASS: TestEnrollConsumerBindsShaDerivedUserID' and grep -cE '^--- PASS: TestEnrollIntakeBindsShaDerivedUserID' patterns in AC1, AC2 and the Verification block; kept the column-0 ^--- PASS: anchor, the exact test-name prefix and test ... -eq 1. | Executed at HEAD: go test ./internal/authz -run '^TestDeriveTenantUserIDProperties$' -count=1 -v prints "--- PASS: TestDeriveTenantUserIDProperties (0.00s)" - Go appends a duration, so a trailing $ can never match. grep -cE '^--- PASS: TestDeriveTenantUserIDProperties$' returned 0 while the same pattern without $ returned 1. The guard was therefore a permanent false RED on a correct implementation and pre-flight could never pass. | Keeping the trailing $ (rejected: unmeetable, permanent false RED); dropping the ^--- PASS: anchor (rejected: could match indented/subtest lines and inflate the count); switching to a === RUN count (rejected: changes what is counted and weakens the column-0 discipline). |
| 2026-11-24 | Pass-2 fix 2 - AC5 BASE re-pinned to the only TKT-347a commit: BASE=7a6a6369f2b1423c3930366318a74b4a64b6a9d9 replaces BASE=a7d43888f6530625a944faea90312825b567f086; the false parenthetical about an empty all-history git log and the RED-at-draft note were rewritten to state the true behavior. git show keeps no -- apps/core filter. | Executed: git log a7d43888..HEAD --grep='Refs: TKT-347a' returns 7a6a6369 (the re-scope commit itself), so PSET held two doc paths and test -n "$PSET" exited 0 - a false GREEN on doc-only changes. With the new BASE, PSET is empty and test -n exits 1 (RED). git merge-base --is-ancestor 7a6a6369... HEAD exits 0 at the moving HEAD, so the BASE stays valid. | Keeping the old BASE (rejected: false GREEN, cannot serve as a RED deliverable guard); filtering git show -- apps/core (rejected: drops proto/ and apps/gateway/ paths and makes the wire guard vacuous); deleting the guard (rejected: removes the no-wire/contract protection). |
| 2026-11-24 | Pass-2 fix 3 - AC4 independently fail-closed: added both exact func guards grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go and grep -qF 'func TestEnrollIntakeBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go to AC4's bar and the Verification block, replacing the ellipsis prose; kept the suite run, the non-allowlisted-FAIL count 0 guard, the providerjourney ok count 1 guard and the five-pre-existing-failure disclosure. | AC4's claimed RED was borrowed from AC1/AC2 prose, so on its own it could not fail for the missing deliverable. Executed at draft: both func guards exit 2 (enrollment_write_bind_test.go does not exist), making AC4 RED independently. TestMintReadsResolvedIDMembershipsDigest remains one of the five disclosed pre-existing failures from TKT-347b's landed commit 6be0f7b50; no TKT-347a commit touches that file. | Leaving the ellipsis as prose only (rejected: vacuous bar); asserting a whole-suite exit 0 (rejected: five pre-existing FAILs make it unsatisfiable); attributing the five failures to 347a (rejected: they reproduce before any 347a change). |
| 2026-11-24 | Pass-2 fix 4 - four false narrative claims softened by addition: (a) the header claim that all prior text is byte-identical was replaced with "Decision log and 2026-11-10 close evidence preserved byte-identically; AC bars and citations re-pinned"; (b) the Implementation-details users conflict pin corrected to ON CONFLICT DO NOTHING at enrollment_bun.go:64, with the (id) column form located at auto_release.go:88; (c) the Verification claim that all draft bars are RED for deliverable absence corrected to name AC5 GREEN at the prior HEAD and AC6 GREEN; (d) AC7 "0 hits" corrected to "rg -c emits no line and exits 1". | Verified the 2026-11-10 decision row md5 is 9ad5da1665ed46d03c5e5969066ec296 at the cut commit 7ea815f5, the pre-fix commit 7a6a6369 and the worktree (byte-identical), but the re-scope rewrote Goal/Background/Scope prose, so the blanket claim was false. grep -n 'ON CONFLICT' enrollment_bun.go shows :64 ON CONFLICT DO NOTHING with no column and auto_release.go:88 ON CONFLICT (id) DO NOTHING. rg -c with no match prints no line and exits 1. | Rewriting existing decision rows or the 2026-11-10 close evidence (rejected: append-only); leaving the false claims standing (rejected: reviewers would grade the implementation details below floor); broadening the edit to other tickets or the README (rejected: ticket-scope discipline). |
| 2026-11-24 | Pass-2 fix 5 - AC5 made fail-closed against doc-only self-reference: added a positive implementation-path presence guard to AC5 (an `apps/core/` PSET count `-ge 1`) and its mirrored Verification line, after the existing `test -n "$PSET"` and proto/gateway count guard; kept `git show` with no path filter and BASE pinned to 7a6a6369f2b1423c3930366318a74b4a64b6a9d9; removed the stale claim that the re-scope commit is the only Refs: TKT-347a commit to date and stated that doc-only ticket-maintenance commits legitimately sit in BASE..HEAD. | The fix lane's own doc-only commit a0c5b55f (Refs: TKT-347a) landed after BASE, so at that HEAD the PSET is exactly docs/sessions/2026-11-24.md and docs/tickets/TKT-347a-write-bind.md: `test -n "$PSET"` exits 0 (a false GREEN) and the proto/gateway guard prints 0, while the `apps/core/` count is 0. The positive count guard is the single mechanism that keeps the bar RED until a real landing adds an `apps/core/` path (expected helper `apps/core/internal/authz/enrollment_write_bind.go` and fixture `apps/core/internal/authz/enrollment_write_bind_test.go`), then GREEN. | Re-pinning BASE to every doc-only fix commit (rejected: the self-reference recurs on the next maintenance commit); `git show -- apps/core` (rejected: filters out proto/ and apps/gateway/ paths, making the wire guard vacuous); deleting AC5 (rejected: loses the no-wire/contract boundary); a bare `test -n "$PSET"` (rejected: white-lists doc-only commits as a false GREEN). |
| 2026-11-24 | Pass-3 fix — AC7 companion fail-closed guard (`grade A[-−]` count 0): kept the existing `rg -c '...grade A\+?'` count-1 bar and added the companion count-0 `test` guard (a sub-floor `rg -c` count with an empty-count fallback to `true`) to AC7 and its Verification mirror; the guard rejects a minus-suffixed (sub-floor) grade in a `-lead`/security audit row | Pass-3 pre-flight confirmed the blocker by execution: a one-line fixture audit row dated 2026-11-24 owned by backend-lead carrying `grade A−` made the existing `grade A\+?` bar print 1 and exit 0 — a false GREEN, because `\+?` matches zero `+` and therefore accepts `grade A` followed by a minus. `A` is the hard floor (`A−` and below FAIL), so the bar could pass without the review it claims to verify. The companion count-0 guard makes the AC fail closed: any sub-floor grade makes it exit 1 (executed fixtures: sub-floor → printed 1, guard exit 1; `grade A` and `grade A+` → count 0, guard exit 0; real ticket at draft → exit 0). The `A[-−]` character class is written so the pattern text itself carries no literal sub-floor grade token, which would self-tick the guard. | Rewriting the original AC7 text (rejected: decision log and landed AC text are append-only; the change is by addition); keeping `grade A\+?` alone (rejected: fail-open, the confirmed blocker); writing a literal sub-floor grade in the regex (rejected: self-ticks the guard); dropping the original count-1 bar (rejected: it is the positive proof a passing review row was filed). |
| 2026-11-24 | **PASS-4 promotion pre-flight: ACCEPT on both halves at one HEAD `a5a5df9ed167ad87a81b1df13fe88f829c3a2c70` (technical implementation-details grade A, lifecycle clean); `draft → open` with README index mirror in this same change.** | Four capped review passes were used (HOLD 3 → HOLD 1 → HOLD 2 → HOLD 1 → ACCEPT). Both final lanes re-executed all seven AC bars: AC1/AC2/AC3/AC4/AC5/AC7 RED solely for absent deliverables or the unfiled review row; AC6 GREEN (doc-integrity REGRESSION=0). The md5 token `9ad5da1665ed46d03c5e5969066ec296` was independently re-verified at cut, pre-fix, pass-3 and HEAD — the earlier `de28a7cf…` challenge was a reviewer extraction error and no change was made. No unmeetable bar, no false tree claim, no unaccepted ADR dependency, no manual/live/recursive check. Per standing auto-promotion the flip needs no separate dispatch instruction; the user's "begin 347a" is the implementation dispatch. | **Promote without the loop** (rejected: standing pre-flight directive). **Promote on one half's ACCEPT** (rejected: dual halves at one HEAD). **Tick ACs at promotion** (rejected: close gates on the built slice). |
| 2026-11-25 | **Implementation landed by addition:** `apps/core/internal/authz/enrollment_write_bind.go` owns the only plaintext-path `DeriveAutoReleaseUserID(` call (`bindEnrollmentUserID(uid, ch, blindTag)`); `enrollment.go:1464` now calls that helper, keeping `DeriveTenantUserID(` and `DeriveAutoReleaseUserID(` counts at 0 in that file, while `cap.UserID` (`:1498`), `ceremony.UserID` (`:1521`) and `EnsureIdentOnly(ctx, ceremony)` (`:1539`) stay byte-identical at their cited lines. Mixed-case/whitespace email and the live-indexer path are pinned by `TestEnrollConsumerBindsShaDerivedUserID`; `TestEnrollIntakeBindsShaDerivedUserID` proves `cap.UserID` authority with the plain path deliberately left on the v5 fallback. | The re-scoped mechanism is settled and AC-pinned: the residual is the plain consumer only and TKT-396's authority must stay single-sourced. The helper is the only seam that keeps TKT-396 AC19's count-0 guard and 347a AC3's count-0 guard green simultaneously. The replaced comment block was kept at the same line count so all three frozen `enrollment.go` line pins remain exactly where the ticket cites them. | Adding `DeriveAutoReleaseUserID` to `enrollment.go` (rejected: breaks TKT-396 AC19); an audience gate or plaintext email (rejected: the exact defect TKT-396 reverted, plus PII at rest); sha from an empty tag (rejected: third unlookupable identity class, fails the pinned nil-indexer fallback). |
| 2026-11-25 | **TKT-335 post-mint replacement left untouched.** | The `claimsHaveProviderSideRole` gate at `auth_grpc.go:223` still covers the pre-347c v5-resolved consumer-only population; no minimal compiling reduction was needed to land the write binding (the server fixtures were adjusted instead), and removing the gate here would strand that population and break TKT-347b's close bar. | Deleting the gate (rejected: contract drift and stranded rows); widening it into a second resolver (rejected: a second identity policy, out of scope). |
| 2026-11-25 | **By-addition supersession of four closed TKT-347b-era server fixtures** (user ruling during implementation after AC4 exposed four new FAILs): `enrollment_wiring_channel_test.go:loginIDFor` and `independent_login_test.go:TestIndependentEmailLogsInEndToEnd` now re-derive the sha id from the wired indexer tag; `TestAutoReleasedProviderMintReplacesConsumerMint`'s negative case seeds `c.consumer` at the converged sha id; `tenant_identity_email_shafirst_test.go:TestLegacyV5RowStillResolvesAndMints` now seeds its pre-existing v5 row directly instead of creating it through `Enroll`. AC4's five-name allowlist and its zero-non-allowlisted-FAIL guard are unchanged and both green. | Executed causation check: temporarily reverting the single `enrollment.go` call site made all four tests pass, proving the failures come from the intended write binding rather than foreign dirty-tree edits. Those fixtures re-derived v5 ids from the anchor to read back identities that `Enroll` now writes under sha; leaving them would make AC4 unsatisfiable. Every change is test-only — no production read-path code, no TKT-347b ticket edit and no allowlist weakening. | Adding the four names to AC4's allowlist (rejected: attrites a regression guard and edits a pinned AC); disabling `deps.BlindIndex` in the shared fixture (rejected: disables the feature under test across the suite); editing TKT-347b (rejected: another ticket's landed evidence). |
| 2026-11-25 | **Cross-ticket handoff + midnight session dating:** TKT-396's unticked AC17 fixture `TestEnrollmentRejectsInvalidCapability` still expects a v5 anchor id for an invalid capability; it remains green today because `capHarness` does not wire `deps.BlindIndex`, but its owner must supersede it by addition if a live-indexer variant is added. TKT-396 itself was not edited. This implementation crossed midnight (local clock `2026-11-25T00:19+08:00`), so its session section is filed in `docs/sessions/2026-11-25.md`, not `2026-11-24.md`, to keep the doc-integrity S3 stamp-vs-file-date check green. | Handoff parity with the dispatch's TKT-396 note; date-correct session filing is the canonical rule when work completes on a new calendar day. | Backdating the stamp into `2026-11-24.md` (rejected: the exact-clock rule forbids it and it would trip S3); editing TKT-396 (rejected: append-only, another ticket's scope). |

## Acceptance criteria

- [ ] AC1 — **Plain `/auth/register` consumer binds the sha derivation (hermetic):** `mkdir -p tmp && test "$( (cd apps/core && set -o pipefail && go test ./internal/authz -run '^TestEnrollConsumerBindsShaDerivedUserID$' -count=1 -v) 2>&1 | tee tmp/tkt347a-ac1.out | grep -cE '^--- PASS: TestEnrollConsumerBindsShaDerivedUserID' )" -eq 1` exits 0 with empty stdout, AND `grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go` exits 0. The fixture enrolls a plain consumer (no capability) with a mixed-case/whitespace email, wires `deps.BlindIndex`, and positively `require.Equal`-asserts one tenant user row, `ident.user_id == DeriveAutoReleaseUserID(tenant, blindTag)`, and unchanged role/membership; no `t.Run` (column-0 PASS count stays exact). RED at draft: the file/tests do not exist (`rg` no match; bare `go test -run` exits 0 with `[no tests to run]`; guarded bar inner count 0, exit 1).
- [ ] AC2 — **Auto-release/provider capability path binds the sha-derived user id (hermetic):** `mkdir -p tmp && test "$( (cd apps/core && set -o pipefail && go test ./internal/authz -run '^TestEnrollIntakeBindsShaDerivedUserID$' -count=1 -v) 2>&1 | tee tmp/tkt347a-ac2.out | grep -cE '^--- PASS: TestEnrollIntakeBindsShaDerivedUserID' )" -eq 1` exits 0 with empty stdout, AND `grep -qF 'func TestEnrollIntakeBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go` exits 0. The fixture drives TKT-396's landed capability authority (`cap.UserID` adopted; `EnsureIdentOnly` ident-only write) and positively asserts one tenant user row, `ident.user_id == cap.UserID == DeriveAutoReleaseUserID(tenant, blindTag)`, with no consumer membership created; no `t.Run`. 347a adds no `DeriveAutoReleaseUserID(` to `enrollment.go` and re-opens no TKT-396 bar. RED at draft for the same deliverable-absence reasons as AC1.
- [ ] AC3 — **No v5 derivation call in `enrollment.go`:** `test "$(grep -cF 'DeriveTenantUserID(' apps/core/internal/authz/enrollment.go)" -eq 0` exits 0 (raw `grep -cF 'DeriveTenantUserID(' apps/core/internal/authz/enrollment.go` prints `0`). The helper outside `enrollment.go` owns the derivation and the documented no-tag legacy fallback. This supersedes TKT-396's frozen `grep -qF 'tenantUserID, err := DeriveTenantUserID(uid, ch)'` presence guard BY ADDITION (recorded above); TKT-396 is not edited. RED at draft (inner count 1 at `enrollment.go:1464`).
- [ ] AC4 — **No new regression in the three touched suites:** `mkdir -p tmp && (cd apps/core && set -o pipefail && go test ./internal/authz/ ./internal/providerjourney/ ./internal/server/ -count=1 2>&1 | tee tmp/tkt347a-ac4.out)`. Guards (capture at `apps/core/tmp/tkt347a-ac4.out`): `test "$(grep -E '^--- FAIL:' apps/core/tmp/tkt347a-ac4.out | sed -E 's/^--- FAIL: ([^ ]+).*/\1/' | sort -u | grep -vE '^(TestComposedSearchDenialWritesOneDenyPathAuditRecord|TestComposedSearchWritesAuditRow|TestMintReadsResolvedIDMembershipsDigest|TestNewJourneyServiceSettleTargetsServiceStore|TestSharedMembershipCensusIsClosedWorldAndNonVacuous)$' | grep -c .)" -eq 0` exits 0 (zero FAILs outside the pinned pre-existing allowlist), and `test "$(grep -cE '^ok[[:space:]]+github.com/csprng/core/internal/providerjourney' apps/core/tmp/tkt347a-ac4.out)" -eq 1` exits 0 (the green package stays green). Two further fail-closed guards are part of this bar: `grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go` exits 0 and `grep -qF 'func TestEnrollIntakeBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go` exits 0. RED at draft: both func guards exit 2 because `enrollment_write_bind_test.go` does not exist; the five allowlisted failures are pre-existing and disclosed in Verification.
- [ ] AC5 — **No wire/contract change in this ticket's landing commits:** with `BASE=7a6a6369f2b1423c3930366318a74b4a64b6a9d9` (verified `git merge-base --is-ancestor 7a6a6369f2b1423c3930366318a74b4a64b6a9d9 HEAD` exits 0, so the BASE stays valid as HEAD moves), `PSET=$(git log ${BASE}..HEAD --format='%H' --grep='Refs: TKT-347a' | while read s; do git show --pretty=format: --name-only "$s"; done | sort -u); test -n "$PSET"` succeeds, then `printf '%s\n' "$PSET" | grep -cE 'proto/|apps/gateway/'` prints `0`, AND `test "$(printf '%s\n' "$PSET" | grep -cE '^apps/core/')" -ge 1` exits 0. Doc-only ticket-maintenance commits carrying this ticket's `Refs:` footer (e.g. the 2026-11-24 pass-2 bar-fix and AC5 self-reference fix commits) legitimately sit in `BASE..HEAD`; they make `PSET` nonempty and `test -n "$PSET"` succeed, so that guard alone cannot prove a landing. The positive `apps/core/` count guard is what makes this bar fail closed: it is RED while the range holds only doc paths and GREEN only when a TKT-347a landing commit actually adds an `apps/core/` path (expected helper `apps/core/internal/authz/enrollment_write_bind.go` and fixture `apps/core/internal/authz/enrollment_write_bind_test.go`). Do NOT add `-- apps/core` to `git show`, which would filter out `proto/` and `apps/gateway/` paths and make the wire guard vacuous. RED at draft: `PSET` holds only the doc paths from doc-only maintenance commits, so `printf '%s\n' "$PSET" | grep -cE '^apps/core/'` counts 0 and `test ... -ge 1` exits 1 — the implementation landing commit is the deliverable.
- [ ] AC6 — **Doc integrity:** `node scripts/gate-doc-integrity.mjs` exits 0 (REGRESSION 0) after this ticket's edits.
- [ ] AC7 — **FULL QA-stage code review filed:** `rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead|security) \| .*grade A\+?' docs/tickets/TKT-347a-write-bind.md` exits 0 printing **1** — a `-lead`/security owner in the `## Audit` table with `grade A` or `grade A+` (A floor; never the implementer). ADDITIONAL fail-closed guard (pass-3 fix, by addition): `test "$(rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead|security) \| .*grade A[-−]' docs/tickets/TKT-347a-write-bind.md || true)" -eq 0` exits 0 — no `-lead`/security audit row carries a sub-floor (minus-suffixed) grade. The `A[-−]` character class is deliberate: the written pattern must not itself contain a literal sub-floor grade token, which would self-tick the guard. Both bars must hold for this AC to pass; the original bar alone is fail-open because `grade A\+?` also matches `grade A` followed by a minus. RED at draft (the original `rg -c` emits no line and exits 1; the companion guard exits 0 because no sub-floor row exists yet).

## Verification

Cut-time gates (this slice, 2026-11-10), the 2026-11-24 re-scope and the 2026-11-24 pass-2 bar fixes are recorded in `## Audit` and the session log. At the final draft HEAD the RED bars are AC1/AC2/AC3/AC4/AC7 (deliverable absence) and AC5 (PSET holds only doc-only ticket-maintenance paths — the positive `apps/core/` guard counts 0, so the range is not empty but has no implementation landing); AC6 is GREEN (doc integrity). AC4 and AC5 were GREEN at the prior draft HEAD for structural reasons and are now independently fail-closed; the implementation-time evidence block is pinned here and pasted by the implementer.

```
AC1  test "$( (cd apps/core && set -o pipefail && go test ./internal/authz -run '^TestEnrollConsumerBindsShaDerivedUserID$' -count=1 -v) 2>&1 | tee tmp/tkt347a-ac1.out | grep -cE '^--- PASS: TestEnrollConsumerBindsShaDerivedUserID' )" -eq 1
     + grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → RED at draft (inner 0, exit 1; no file)
AC2  test "$( (cd apps/core && set -o pipefail && go test ./internal/authz -run '^TestEnrollIntakeBindsShaDerivedUserID$' -count=1 -v) 2>&1 | tee tmp/tkt347a-ac2.out | grep -cE '^--- PASS: TestEnrollIntakeBindsShaDerivedUserID' )" -eq 1
     + grep -qF 'func TestEnrollIntakeBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go      → RED at draft (inner 0, exit 1; no file)
AC3  test "$(grep -cF 'DeriveTenantUserID(' apps/core/internal/authz/enrollment.go)" -eq 0  → RED at draft (inner 1 at enrollment.go:1464)
AC4  (cd apps/core && set -o pipefail && go test ./internal/authz/ ./internal/providerjourney/ ./internal/server/ -count=1)
     + grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go + grep -qF 'func TestEnrollIntakeBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go + zero FAILs outside the five-name allowlist + providerjourney ok count 1 → RED at draft (both func guards exit 2, no test file)
AC5  PSET from BASE=7a6a6369f2b1423c3930366318a74b4a64b6a9d9 over --grep='Refs: TKT-347a'; test -n "$PSET"; grep -cE 'proto/|apps/gateway/' → 0; test "$(printf '%s\n' "$PSET" | grep -cE '^apps/core/')" -ge 1 → 1  → RED at draft (PSET holds only doc-only maintenance paths; apps/core count 0; positive guard exit 1)
AC6  node scripts/gate-doc-integrity.mjs  → REGRESSION 0 (executed at the re-scope HEAD: exit 0)
AC7  rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead|security) \| .*grade A\+?' docs/tickets/TKT-347a-write-bind.md  → RED at draft (no `rg -c` line; exit 1)
     + companion guard (pass-3 fix): test "$(rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead|security) \| .*grade A[-−]' docs/tickets/TKT-347a-write-bind.md || true)" -eq 0  → GREEN at draft (no sub-floor row; empty count; exit 0); GREEN at close on a `grade A`/`grade A+` review row; RED (exit 1) if any `-lead`/security audit row carries a minus-suffixed sub-floor grade
```

**Pass-2 re-execution — final draft HEAD `90b54610c2436ca5da37b1c8416c15f4984906c6` (all seven bars, exact command + exit):**

```
AC1  test "$( (cd apps/core && set -o pipefail && go test ./internal/authz -run '^TestEnrollConsumerBindsShaDerivedUserID$' -count=1 -v) 2>&1 | tee tmp/tkt347a-ac1.out | grep -cE '^--- PASS: TestEnrollConsumerBindsShaDerivedUserID' )" -eq 1  → exit 1 (inner count 0)
     grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 2 (file absent)  => RED
AC2  test "$( (cd apps/core && set -o pipefail && go test ./internal/authz -run '^TestEnrollIntakeBindsShaDerivedUserID$' -count=1 -v) 2>&1 | tee tmp/tkt347a-ac2.out | grep -cE '^--- PASS: TestEnrollIntakeBindsShaDerivedUserID' )" -eq 1  → exit 1 (inner count 0)
     grep -qF 'func TestEnrollIntakeBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 2 (file absent)  => RED
AC3  test "$(grep -cF 'DeriveTenantUserID(' apps/core/internal/authz/enrollment.go)" -eq 0  → exit 1 (raw count 1 at enrollment.go:1464)  => RED
AC4  (cd apps/core && set -o pipefail && go test ./internal/authz/ ./internal/providerjourney/ ./internal/server/ -count=1 2>&1 | tee tmp/tkt347a-ac4.out)  → exit 1 (exactly the five allowlisted FAILs)
     test "$(grep -E '^--- FAIL:' apps/core/tmp/tkt347a-ac4.out | sed -E ... | grep -vE '^(five-name allowlist)$' | grep -c .)" -eq 0  → exit 0
     test "$(grep -cE '^ok[[:space:]]+github.com/csprng/core/internal/providerjourney' apps/core/tmp/tkt347a-ac4.out)" -eq 1  → exit 0
     grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 2
     grep -qF 'func TestEnrollIntakeBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 2  => RED (both func guards)
AC5  BASE=7a6a6369f2b1423c3930366318a74b4a64b6a9d9; PSET=$(git log ${BASE}..HEAD --format='%H' --grep='Refs: TKT-347a' | while read s; do git show --pretty=format: --name-only "$s"; done | sort -u)  → PSET empty
     test -n "$PSET"  → exit 1; printf '%s\n' "$PSET" | grep -cE 'proto/|apps/gateway/'  → count 0 (grep exit 1); git merge-base --is-ancestor 7a6a6369f2b1423c3930366318a74b4a64b6a9d9 HEAD  → exit 0  => RED
AC6  node scripts/gate-doc-integrity.mjs  → exit 0, REGRESSION=0 (HISTORICAL-DISCLOSED=302, PLACEHOLDER=1, UNDATED=1 reported only)  => GREEN
AC7  rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead|security) \| .*grade A\+?' docs/tickets/TKT-347a-write-bind.md  → no line printed, exit 1  => RED
```

**Post-pass-2 AC5 self-reference fix — re-execution at draft HEAD `a0c5b55f3e2b060da8aafb858de630422f40f594` (all seven bars, exact command + exit):**

```
AC1  test "$( (cd apps/core && set -o pipefail && go test ./internal/authz -run '^TestEnrollConsumerBindsShaDerivedUserID$' -count=1 -v) 2>&1 | tee tmp/tkt347a-ac1.out | grep -cE '^--- PASS: TestEnrollConsumerBindsShaDerivedUserID' )" -eq 1  → exit 1 (inner count 0)
     grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 2 (file absent)  => RED
AC2  test "$( (cd apps/core && set -o pipefail && go test ./internal/authz -run '^TestEnrollIntakeBindsShaDerivedUserID$' -count=1 -v) 2>&1 | tee tmp/tkt347a-ac2.out | grep -cE '^--- PASS: TestEnrollIntakeBindsShaDerivedUserID' )" -eq 1  → exit 1 (inner count 0)
     grep -qF 'func TestEnrollIntakeBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 2 (file absent)  => RED
AC3  test "$(grep -cF 'DeriveTenantUserID(' apps/core/internal/authz/enrollment.go)" -eq 0  → exit 1 (raw count 1 at enrollment.go:1464)  => RED
AC4  (cd apps/core && set -o pipefail && go test ./internal/authz/ ./internal/providerjourney/ ./internal/server/ -count=1 2>&1 | tee tmp/tkt347a-ac4.out)  → exit 1 (exactly the five allowlisted FAILs)
     test "$(grep -E '^--- FAIL:' apps/core/tmp/tkt347a-ac4.out | sed -E ... | grep -vE '^(five-name allowlist)$' | grep -c .)" -eq 0  → exit 0
     test "$(grep -cE '^ok[[:space:]]+github.com/csprng/core/internal/providerjourney' apps/core/tmp/tkt347a-ac4.out)" -eq 1  → exit 0
     grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 2
     grep -qF 'func TestEnrollIntakeBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 2  => RED (both func guards)
AC5  BASE=7a6a6369f2b1423c3930366318a74b4a64b6a9d9; PSET=$(git log ${BASE}..HEAD --format='%H' --grep='Refs: TKT-347a' | while read s; do git show --pretty=format: --name-only "$s"; done | sort -u)  → PSET = docs/sessions/2026-11-24.md + docs/tickets/TKT-347a-write-bind.md (doc-only)
     git merge-base --is-ancestor 7a6a6369f2b1423c3930366318a74b4a64b6a9d9 HEAD  → exit 0
     test -n "$PSET"  → exit 0 (doc paths only; not a landing proof)
     printf '%s\n' "$PSET" | grep -cE 'proto/|apps/gateway/'  → count 0 (grep exit 1)
     printf '%s\n' "$PSET" | grep -cE '^apps/core/'  → count 0 (inner exit 1)
     test "$(printf '%s\n' "$PSET" | grep -cE '^apps/core/')" -ge 1  → exit 1  => RED
AC6  node scripts/gate-doc-integrity.mjs  → exit 0, REGRESSION=0  => GREEN
AC7  rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead|security) \| .*grade A\+?' docs/tickets/TKT-347a-write-bind.md  → no line printed, exit 1  => RED
```

The fix's own landing commit is doc-only (ticket + session section), so PSET in `BASE..HEAD` stays doc-only and these exits are unchanged at the landing HEAD.

**Pass-3 re-execution — final draft HEAD `48748fceacd64e8b69312ef825ec929c0a673706` (all seven bars, exact command + exit; the AC7 fail-open fix was added by this pass):**

```
AC1  test "$( (cd apps/core && set -o pipefail && go test ./internal/authz -run '^TestEnrollConsumerBindsShaDerivedUserID$' -count=1 -v) 2>&1 | tee tmp/tkt347a-ac1.out | grep -cE '^--- PASS: TestEnrollConsumerBindsShaDerivedUserID' )" -eq 1  → exit 1 (inner count 0)
     grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 2 (file absent)  => RED
AC2  test "$( (cd apps/core && set -o pipefail && go test ./internal/authz -run '^TestEnrollIntakeBindsShaDerivedUserID$' -count=1 -v) 2>&1 | tee tmp/tkt347a-ac2.out | grep -cE '^--- PASS: TestEnrollIntakeBindsShaDerivedUserID' )" -eq 1  → exit 1 (inner count 0)
     grep -qF 'func TestEnrollIntakeBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 2 (file absent)  => RED
AC3  test "$(grep -cF 'DeriveTenantUserID(' apps/core/internal/authz/enrollment.go)" -eq 0  → exit 1 (raw count 1 at enrollment.go:1464)  => RED
AC4  (cd apps/core && set -o pipefail && go test ./internal/authz/ ./internal/providerjourney/ ./internal/server/ -count=1 2>&1 | tee tmp/tkt347a-ac4.out)  → exit 1 (exactly the five allowlisted FAILs)
     test "$(grep -E '^--- FAIL:' apps/core/tmp/tkt347a-ac4.out | sed -E ... | grep -vE '^(five-name allowlist)$' | grep -c .)" -eq 0  → exit 0
     test "$(grep -cE '^ok[[:space:]]+github.com/csprng/core/internal/providerjourney' apps/core/tmp/tkt347a-ac4.out)" -eq 1  → exit 0
     grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 2
     grep -qF 'func TestEnrollIntakeBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 2  => RED (both func guards)
AC5  BASE=7a6a6369f2b1423c3930366318a74b4a64b6a9d9; git merge-base --is-ancestor 7a6a6369f2b1423c3930366318a74b4a64b6a9d9 HEAD  → exit 0
     PSET=$(git log ${BASE}..HEAD --format='%H' --grep='Refs: TKT-347a' | while read s; do git show --pretty=format: --name-only "$s"; done | sort -u)  → docs/sessions/2026-11-24.md + docs/tickets/TKT-347a-write-bind.md (doc-only)
     test -n "$PSET"  → exit 0 (doc paths only; not a landing proof)
     printf '%s\n' "$PSET" | grep -cE 'proto/|apps/gateway/'  → count 0 (grep exit 1)
     printf '%s\n' "$PSET" | grep -cE '^apps/core/'  → count 0 (grep exit 1)
     test "$(printf '%s\n' "$PSET" | grep -cE '^apps/core/')" -ge 1  → exit 1  => RED
AC6  node scripts/gate-doc-integrity.mjs  → exit 0, REGRESSION=0 (HISTORICAL-DISCLOSED=302, PLACEHOLDER=1, UNDATED=1 reported only)  => GREEN
AC7  rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead|security) \| .*grade A\+?' docs/tickets/TKT-347a-write-bind.md  → no line printed, exit 1
     test "$(rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead|security) \| .*grade A[-−]' docs/tickets/TKT-347a-write-bind.md || true)" -eq 0  → exit 0 (no sub-floor row exists yet)  => RED (original count-1 bar)
```

AC7 companion-guard fixtures (executed at the same HEAD with temporary fixture files outside the repository, never written into this ticket):

```
fixture A (sub-floor row: dated 2026-11-24, owner backend-lead, `grade A−`):
  rg -c '<original grade A\+? bar>' <fixture>          → printed 1, exit 0   (confirms the fail-open blocker)
  rg -c '<companion grade A[-−] pattern>' <fixture>    → printed 1, exit 0
  test "$(rg -c '<companion>' <fixture> || true)" -eq 0 → exit 1            (REJECTED — correct)
fixture B (passing rows: `grade A` by backend-lead and `grade A+` by security):
  rg -c '<companion grade A[-−] pattern>' <fixture>    → no line printed, exit 1
  test "$(rg -c '<companion>' <fixture> || true)" -eq 0 → exit 0            (ACCEPTED — correct)
real ticket at draft: companion guard                   → exit 0            (ACCEPTED — correct)
literal-sub-floor-token search (`rg -nF 'grade A−'`) in this ticket → exit 1 (no literal token; the pattern is written as `A[-−]`)
```

This pass's landing commit is doc-only (ticket + session section), so `PSET` in `BASE..HEAD` stays doc-only and all seven exits above are unchanged at the landing HEAD.

AC4 pre-existing failures disclosed with evidence (draft HEAD `5ee13d585`, capture `apps/core/tmp/tkt347a-ac4.out`, go test without `-v` so no `--- PASS` lines are printed):

| Test | Class | Evidence |
| --- | --- | --- |
| `TestComposedSearchDenialWritesOneDenyPathAuditRecord` | env | `CSPRNG_RLS_TEST_DATABASE_URL is not set` (`deny_path_telemetry_test.go:71`) |
| `TestComposedSearchWritesAuditRow` | env | `CSPRNG_RLS_TEST_DATABASE_URL is not set` (`pipeline_wiring_observability_test.go:124`) |
| `TestSharedMembershipCensusIsClosedWorldAndNonVacuous` | env | `role "csprng_rls_test" does not exist` (`memberships_census_bun_integration_test.go:314`) |
| `TestNewJourneyServiceSettleTargetsServiceStore` | pre-existing baseline | `status = "provisioning", want active` (`journey_grpc_settle_test.go:108`; also recorded in TKT-347b's close) |
| `TestMintReadsResolvedIDMembershipsDigest` | pre-existing at this HEAD | `invalid or expired token` (`tenant_identity_email_shafirst_test.go:151`); reproduces in isolation; not one of TKT-347b's four baselines — recorded here without attributing a cause |

Package results: `ok internal/providerjourney`; `FAIL internal/authz` and `FAIL internal/server` with exactly the five names above. If any allowlisted failure clears at a later HEAD, re-pin the allowlist by addition — do not treat the improvement as a regression.

**Implementation-time execution — landing commit `a6f15039e512caab9e0e9df47b8321d09c8e2534` (exact command + exit + output):**

```
AC1  mkdir -p tmp && test "$( (cd apps/core && set -o pipefail && go test ./internal/authz -run '^TestEnrollConsumerBindsShaDerivedUserID$' -count=1 -v) 2>&1 | tee tmp/tkt347a-ac1.out | grep -cE '^--- PASS: TestEnrollConsumerBindsShaDerivedUserID' )" -eq 1  → exit 0 (inner count 1; captured "--- PASS: TestEnrollConsumerBindsShaDerivedUserID (0.00s)")
     grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 0
AC2  mkdir -p tmp && test "$( (cd apps/core && set -o pipefail && go test ./internal/authz -run '^TestEnrollIntakeBindsShaDerivedUserID$' -count=1 -v) 2>&1 | tee tmp/tkt347a-ac2.out | grep -cE '^--- PASS: TestEnrollIntakeBindsShaDerivedUserID' )" -eq 1  → exit 0 (inner count 1; captured "--- PASS: TestEnrollIntakeBindsShaDerivedUserID (0.00s)")
     grep -qF 'func TestEnrollIntakeBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 0
AC3  test "$(grep -cF 'DeriveTenantUserID(' apps/core/internal/authz/enrollment.go)" -eq 0  → exit 0 (raw count 0)
AC4  mkdir -p tmp && (cd apps/core && set -o pipefail && go test ./internal/authz/ ./internal/providerjourney/ ./internal/server/ -count=1 2>&1 | tee tmp/tkt347a-ac4.out)  → exit 1 (exactly the five allowlisted FAILs)
     test "$(grep -E '^--- FAIL:' apps/core/tmp/tkt347a-ac4.out | sed -E 's/^--- FAIL: ([^ ]+).*/\1/' | sort -u | grep -vE '^(TestComposedSearchDenialWritesOneDenyPathAuditRecord|TestComposedSearchWritesAuditRow|TestMintReadsResolvedIDMembershipsDigest|TestNewJourneyServiceSettleTargetsServiceStore|TestSharedMembershipCensusIsClosedWorldAndNonVacuous)$' | grep -c .)" -eq 0  → exit 0
     test "$(grep -cE '^ok[[:space:]]+github.com/csprng/core/internal/providerjourney' apps/core/tmp/tkt347a-ac4.out)" -eq 1  → exit 0
     grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 0
     grep -qF 'func TestEnrollIntakeBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 0
     package results: FAIL internal/authz, ok internal/providerjourney, FAIL internal/server; FAIL names = exactly the five-name allowlist
AC5  BASE=7a6a6369f2b1423c3930366318a74b4a64b6a9d9; git merge-base --is-ancestor ... HEAD  → exit 0
     PSET=$(git log ${BASE}..HEAD --format='%H' --grep='Refs: TKT-347a' | while read s; do git show --pretty=format: --name-only "$s"; done | sort -u)  → six apps/core paths (the four server fixtures + helper + fixture + enrollment.go) plus doc paths
     test -n "$PSET"  → exit 0; printf '%s\n' "$PSET" | grep -cE 'proto/|apps/gateway/'  → 0; printf '%s\n' "$PSET" | grep -cE '^apps/core/'  → 6
     test "$(printf '%s\n' "$PSET" | grep -cE '^apps/core/')" -ge 1  → exit 0
AC6  node scripts/gate-doc-integrity.mjs  → exit 0, TOTALS REGRESSION=0 (HISTORICAL-DISCLOSED=302, PLACEHOLDER=1, UNDATED=1 reported only)
AC7  rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead|security) \| .*grade A\+?' docs/tickets/TKT-347a-write-bind.md  → no line printed, exit 1  (RED at implementer stage: the A-floor code review belongs to the team lead at QA, never the implementer)
     test "$(rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead|security) \| .*grade A[-−]' docs/tickets/TKT-347a-write-bind.md || true)" -eq 0  → exit 0
Toolchain: cd apps/core && go build ./...  → exit 0; go vet ./...  → exit 0
gofmt -l on touched Go files (enrollment.go, enrollment_write_bind.go, enrollment_write_bind_test.go, independent_login_test.go, tenant_identity_email_shafirst_test.go)  → empty output, exit 0
gofmt -l apps/core/internal/server/enrollment_wiring_channel_test.go  → flagged, but the only diff is a pre-existing typographic quote in an untouched comment at line 346 (the file is flagged at HEAD too); left byte-identical as a recorded follow-up, not a drive-by fix.
```

**QA-lane re-execution at HEAD `ece35d1bbcf932254ceaa0a0b9afb9699dc51ffe` (independent of the implementer's block above; exact command + exit; no AC ticked, no status flip, no close verdict):**

```
Tree/footer preconditions:
  git status --short -- docs/tickets/TKT-347a-write-bind.md docs/sessions/2026-11-25.md  → empty output, exit 0
  git log --oneline --grep='Refs: TKT-347a'  → ece35d1bb, ba248e85f, a6f15039e, b8b7de265, a5a5df9ed, 48748fcea, a0c5b55f3, 7a6a6369f
  git show -s --format=%B a6f15039e / ba248e85f / ece35d1bb  → each body carries "Refs: TKT-347a"; a6f15039e holds the six apps/core paths, ba248e85f the ticket + session, ece35d1bb the ticket

Suite (full captured output; the noisy per-test application-log lines are omitted here but the complete raw stream is preserved at apps/core/tmp/tkt347a-ac4.out and at the shell capture):
  cd apps/core && go test ./internal/authz/ ./internal/providerjourney/ ./internal/server/ -count=1 -coverprofile=coverage.out  → exit 1
  --- FAIL: TestSharedMembershipCensusIsClosedWorldAndNonVacuous (0.61s)
  --- FAIL: TestComposedSearchDenialWritesOneDenyPathAuditRecord (0.00s)
  --- FAIL: TestNewJourneyServiceSettleTargetsServiceStore (0.00s)
  --- FAIL: TestComposedSearchWritesAuditRow (0.00s)
  --- FAIL: TestMintReadsResolvedIDMembershipsDigest (0.00s)
  FAIL	github.com/csprng/core/internal/authz	24.327s
  ok  	github.com/csprng/core/internal/providerjourney	0.031s	coverage: 65.4% of statements
  FAIL	github.com/csprng/core/internal/server	37.075s
  coverage: 74.9% of statements
  coverage: 70.3% of statements
  Five FAIL names = exactly the AC4 allowlist; zero non-allowlisted FAILs. Not fixed, not attributed to 347a.

Coverage:
  cd apps/core && go tool cover -func=coverage.out  → exit 0
  github.com/csprng/core/internal/authz/enrollment_write_bind.go:28:		bindEnrollmentUserID				100.0%
  total:										(statements)					71.9%

AC bars (all re-executed exactly as written):
  AC1  test "$( (cd apps/core && set -o pipefail && go test ./internal/authz -run '^TestEnrollConsumerBindsShaDerivedUserID$' -count=1 -v) 2>&1 | tee tmp/tkt347a-ac1.out | grep -cE '^--- PASS: TestEnrollConsumerBindsShaDerivedUserID' )" -eq 1  → exit 0 (captured "--- PASS: TestEnrollConsumerBindsShaDerivedUserID (0.00s)")
       grep -qF 'func TestEnrollConsumerBindsShaDerivedUserID' apps/core/internal/authz/enrollment_write_bind_test.go  → exit 0
  AC2  same form for ^TestEnrollIntakeBindsShaDerivedUserID$  → exit 0 (captured "--- PASS: TestEnrollIntakeBindsShaDerivedUserID (0.00s)"); func guard → exit 0
  AC3  test "$(grep -cF 'DeriveTenantUserID(' apps/core/internal/authz/enrollment.go)" -eq 0  → exit 0 (raw count 0)
  AC4  suite bar  → exit 1 (exactly the five allowlisted FAILs above)
       test "$(grep -E '^--- FAIL:' apps/core/tmp/tkt347a-ac4.out | sed -E ... | grep -vE '^(five-name allowlist)$' | grep -c .)" -eq 0  → exit 0
       test "$(grep -cE '^ok[[:space:]]+github.com/csprng/core/internal/providerjourney' apps/core/tmp/tkt347a-ac4.out)" -eq 1  → exit 0
       both func guards  → exit 0 / exit 0
  AC5  git merge-base --is-ancestor 7a6a6369f2b1423c3930366318a74b4a64b6a9d9 HEAD  → exit 0
       PSET = six apps/core paths + docs/sessions/2026-11-24.md + docs/sessions/2026-11-25.md + docs/tickets/README.md + docs/tickets/TKT-347a-write-bind.md
       test -n "$PSET"  → exit 0; printf '%s\n' "$PSET" | grep -cE 'proto/|apps/gateway/'  → 0 (grep exit 1)
       printf '%s\n' "$PSET" | grep -cE '^apps/core/'  → 6; test "$(...)" -ge 1  → exit 0
  AC6  node scripts/gate-doc-integrity.mjs  → exit 0, TOTALS REGRESSION=0 (HISTORICAL-DISCLOSED=302, PLACEHOLDER=1, UNDATED=1 reported only); VERDICT PASS
  AC7  rg -c '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| (backend-lead|security) \| .*grade A\+?' docs/tickets/TKT-347a-write-bind.md  → no line printed, exit 1 (expected RED at QA stage: the A-floor review row is the team lead's, not filed by this lane)
       companion guard in the canonical zsh  → exit 0 (raw rg -c prints no line and exits 1, i.e. zero sub-floor rows). Shell-portability note: the identical `test "$(rg -c ... || true)" -eq 0` text under `bash -c` exits 2 (`test: : integer expected`, empty stdout under bash arithmetic); the property checked — zero sub-floor review rows — holds in both shells.

Toolchain:
  cd apps/core && go vet ./...  → exit 0 (empty output)
  cd apps/core && go build ./...  → exit 0 (empty output)
  gofmt -l on the six touched Go files  → only apps/core/internal/server/enrollment_wiring_channel_test.go; diff against HEAD for that file is empty (worktree byte-identical), so the typographic quote in the untouched comment at :346 is pre-existing and left byte-identical as a disclosed follow-up

Verdict for the code-review precondition: scoped tree clean, every touched path committed under this ticket's own footer, toolchain clean for the touched packages — gates are GREEN to hand to the team lead. AC7 remains RED solely for the lead's review row; ACs stay unticked, Status unchanged.
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | project-manager | Ticket cut: `docs/tickets/TKT-347a-write-bind.md` | draft; findings verified against HEAD at cut (enrollment.go:1340/1400, tenant_identity_bun.go:1066/1119-1154, tenant_provider_identity.go:39-43, tenant_identity.go:355/422-431, auto_release.go:206/216, tenant_invite.go:257, founder_seed.go:145); no code, no ACs ticked; execution blocked on promotion pre-flight |
| 2026-11-24 | project-manager | Re-scope by addition: AC bars, citations, Decision-log rows, template hygiene | draft; Status unchanged, 0/7 ACs ticked; all bars re-executed RED for deliverable absence; no code, no other ticket, no README; landing SHA recorded in Files touched at commit time |
| 2026-11-25 | backend-testing | QA test gate re-run at HEAD ece35d1bbcf932254ceaa0a0b9afb9699dc51ffe; `cd apps/core && go test ./internal/authz/ ./internal/providerjourney/ ./internal/server/ -count=1 -coverprofile=coverage.out` | exit 1 with exactly the five AC4-allowlisted pre-existing FAILs (no new FAIL); `go tool cover -func=coverage.out` exit 0 with new logic `bindEnrollmentUserID` 100.0% and total 71.9% (authz 74.9%, providerjourney 65.4%, server 70.3%) — all above the 60% internal-package floor; AC1 0/0, AC2 0/0, AC3 0, AC4 suite 1 plus non-allow 0 and providerjourney-ok 0 and both func guards 0/0, AC5 ancestor 0 and PSET 6 apps/core paths with 0 proto/gateway and positive guard 0, AC6 0 with REGRESSION 0; AC7 review-row bar 1 (lead's row pending) and companion guard 0 in zsh. Full commands and pasted log lines in `## Verification`. Refs: TKT-347a |
| 2026-11-25 | backend-qa | Static analysis at HEAD ece35d1bbcf932254ceaa0a0b9afb9699dc51ffe; `cd apps/core && go vet ./...` and `go build ./...`; `gofmt -l` on the six touched Go files | `go vet ./...` exit 0 (empty output); `go build ./...` exit 0 (empty output); `gofmt -l` empty except apps/core/internal/server/enrollment_wiring_channel_test.go, whose only diff is a pre-existing typographic quote in an untouched comment at :346 (file byte-identical to HEAD) — disclosed follow-up, not changed and not this ticket's finding. Toolchain precondition for the code review is clean for the touched packages. No code-review row filed by this lane (lead-owned); no AC ticked; Status unchanged. Refs: TKT-347a |

## Files touched (TKT-347a)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-347a-write-bind.md | 2026-11-10 | — |
| docs/tickets/README.md | 2026-11-10 | — |
| docs/sessions/2026-11-10.md | 2026-11-10 | — |
| docs/tickets/TKT-347a-write-bind.md | 2026-11-24 | — |
| apps/core/internal/authz/enrollment.go | 2026-11-25 | a6f15039e512caab9e0e9df47b8321d09c8e2534 |
| apps/core/internal/authz/enrollment_write_bind.go | 2026-11-25 | a6f15039e512caab9e0e9df47b8321d09c8e2534 |
| apps/core/internal/authz/enrollment_write_bind_test.go | 2026-11-25 | a6f15039e512caab9e0e9df47b8321d09c8e2534 |
| apps/core/internal/server/enrollment_wiring_channel_test.go | 2026-11-25 | a6f15039e512caab9e0e9df47b8321d09c8e2534 |
| apps/core/internal/server/independent_login_test.go | 2026-11-25 | a6f15039e512caab9e0e9df47b8321d09c8e2534 |
| apps/core/internal/server/tenant_identity_email_shafirst_test.go | 2026-11-25 | a6f15039e512caab9e0e9df47b8321d09c8e2534 |
| docs/tickets/TKT-347a-write-bind.md | 2026-11-25 | ba248e85f2cb8c259c817db3dc959473a01b2793 (evidence); SHA-text fixup in the follow-up doc commit |
| docs/sessions/2026-11-25.md | 2026-11-25 | ba248e85f2cb8c259c817db3dc959473a01b2793 (evidence); SHA-text fixup in the follow-up doc commit |

## Risks / open questions

- **Hash collision between sha-derived ids** — negligible (128-bit truncated SHA-256 over distinct tenant\x00-tag inputs; the auto-release has shipped this derivation since ADR-040). Record, do not re-model live.
- **Unlinkability residual is the same class as TKT-141 F4 (v5)** — anyone holding the (tenant, email) pair can recompute the id; the residual re-model (sha vs v5 of equal class) is [TKT-347d](TKT-347d-docs-residual-sync.md)'s bar, not this ticket's.
- **TKT-348 interlock** — rows this ticket writes are sha-bound but may still be unopenable under the pending AAD ruling (the AAD referent is TKT-348's deliverable, security-owned). No claim of bundle-openability is made here.
- **First-ceremony-wins under `ident.user_id` UNIQUE** — behavior unchanged from today (v5 derivation had the same UNIQUE convergence); recorded so the implementer does not "improve" it.
- **Tag drift** — the tag is read from `Enroll`'s already-computed `blindTag`; negative path: mixed-case/whitespace email must produce the same tag the indexer produced. Mitigation pinned: never re-normalize inline, never re-implement the indexer. Caught by AC1.
- **No-tag edge (pinned, not open)** — nil indexer keeps the v5 legacy class via the helper; a live indexer returning an empty tag still fails closed at `enrollment.go:1268-1270`. No third identity class, no new denial envelope. If a reviewer prefers refusing all no-tag enrollments, the answer is the 2026-11-24 fail-closed decision row, not an unrecorded change.
- **TKT-396 frozen-guard supersession** — AC3's bar contradicts TKT-396 AC3's presence grep by design; the supersession is recorded by addition above and TKT-396 stays byte-identical. Any reviewer objection is answered from that row.
- **`tenant_invite.go:436` / `journey_grpc.go:536` keep v5** — intentional (non-C-side); the retired `founder_seed.go` citation is withdrawn by addition.
- **Pre-flight may reject the ACs as written** — that is the loop working; fix at the row, re-review, max 10 passes.
