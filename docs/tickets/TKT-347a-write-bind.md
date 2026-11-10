<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-347a — Universal derivation on the write path (child of TKT-347)

> Child of [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md) — the universal-derivation ruling recorded in its Decision log on 2026-11-10.

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, authz, crypto
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`

## Goal

The enrollment ceremony binds **every NEW C-side enrollment** — the plain `/auth/register` consumer path and the provider-intake completion alike — to the sha256(tenant, email_lookup tag) derivation (`DeriveAutoReleaseUserID`), for **both `c.consumer` and `c.independent`**, under ONE rule. After this ticket, `DeriveTenantUserID` (the v5 anchor-derived id, `apps/core/internal/authz/tenant_identity.go:422`) is **not called on the write path**; it survives only as the legacy/migration fallback the read path still needs (TKT-347b) and for pre-existing rows (TKT-347c). The enrollment ceremony (`EnsureTenantIdentityTx` / the Enroll path — `req.UserID` derived at `apps/core/internal/authz/enrollment.go:1400`; the `users`/`ident`/`memberships`/`consumers` party row written inside `ensureTenantIdentityTx`, `apps/core/internal/authz/tenant_identity_bun.go:1066`, INSERTs at `:1119-1154`) binds `ident.user_id` to the sha-derived id instead of the v5 id. This executes the 2026-11-10 ruling row of the parent; the direction is decided, not open.

## Background / context

All findings verified against HEAD on 2026-11-10 (see [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md) Background for the full trace). The defect this ticket removes on the write path:

- The auto-release writer (`apps/core/internal/providerjourney/auto_release.go:206,216`) derives the tenant-local id as `DeriveAutoReleaseUserID(tenantID, emailLookup)` = `uuid.FromBytes(sha256(tenantID + "\x00" + emailLookup)[:16])` (`apps/core/internal/authz/tenant_provider_identity.go:39-43`) and writes `users`/`memberships` (`c.independent`)/`providers`/`provider_activation_outbox` with NO `ident` row and NO anchor row.
- The enrollment ceremony derives `tenantUserID, err := DeriveTenantUserID(uid, ch)` at `apps/core/internal/authz/enrollment.go:1400` (`uuid.NewSHA1` over the public `tenantIdentityNamespace` and `anchorID.String() + "|" + ch.ScopeKey()`, `tenant_identity.go:422-431`, namespace at `:355`) and binds the ceremony's `ident`/`memberships` (`c.consumer`)/`consumers` party row/`users` row to THAT id.
- `ON CONFLICT (id) DO NOTHING` (`auto_release.go:76`, `tenant_identity_bun.go:113`) can therefore never converge the two. Every wizard-completed intake today lands TWO tenant-local `users` rows for one human (live ggwp evidence, recorded on the parent 2026-11-10).

The 2026-11-10 ruling (parent Decision log, "RULING — universal derivation for every C-side enrollment", owner user, choice A): the tenant-local user id SHALL be `DeriveAutoReleaseUserID(tenant, email_lookup tag)` for BOTH `c.consumer` and `c.independent`; the ceremony writes `ident` bound to that id; `DeriveTenantUserID` retires as the general derivation and is kept only as the legacy/migration fallback; the row-A/row-B duplicate class dies structurally for every new enrollment. The anchor read still happens at enrollment for `GetOrCreateUser` (the anchor is routing-only per ADR-025 §6, [ADR-025 §6 Shared anchor doctrine](../adr/ADR-025-tenant-isolated-identity.md#6-shared-anchor-doctrine)) — what changes is WHICH id the ceremony binds. The sha-derived id is computable from the blind tag: the SAME tag derivation the anchor flow is already blind-indexing (the email the anchor flow is already blind-indexing is normalized + tagged by the enrollment path; `GetOrCreateUser` computes its lookup tag the same way — see `apps/core/internal/authz/enrollment.go:1340` → Bun impl `enrollment_bun.go:184`). Row A for provider intake and migrated consumer identities converge on ONE derivation; `ON CONFLICT` semantics are unchanged (`ident.user_id` UNIQUE gives first-ceremony-wins, protecting against double enroll). Consumers' `party` row + `memberships` + `users` all write with the same id — no row CONTENT changes, only the id value.

Interlocks (record, do not resolve here): [TKT-348](TKT-348-sub-aad-binding-mismatch.md) owns the AAD-`sub` referent ruling; this ticket's write-path change does NOT repair the AAD binding and does not depend on it. Rows written before the TKT-348 ruling lands are the wizard population whose bundles are unopenable either way until TKT-348 rules — recorded on the parent (2026-11-10, TKT-348 interlock row).

## Scope

- In scope:
  - The ceremony binding change: `req.UserID` (and therefore every write inside `ensureTenantIdentityTx` — `users`, `ident`, `memberships`, `consumers` party row) binds `DeriveAutoReleaseUserID(tenantIDString, tag)` instead of `DeriveTenantUserID(uid, ch)`.
  - Deriving the tag on the enroll path through the SAME blind-index function the anchor flow uses (single derivation, no second discipline). If the enroll path does not already compute the tag as a named value, thread it out of the anchor lookup rather than re-implementing it.
  - Consumer (`/auth/register`) and provider-intake completion both take the one rule — no per-population fork.
  - The TKT-335 post-mint replacement (`ExchangeAssertion` post-mint step, `apps/core/internal/server/auth_grpc.go:223-247`; `claimsHaveProviderSideRole` gate) is reduced here **only if minimally possible** (e.g. collapsing a redundant branch whose inputs no longer occur for sha-bound rows); otherwise it is left untouched for TKT-347b and the reason is recorded in the Decision log. Do NOT widen or re-scope it here.
  - Hermetic verification tests (see `## Implementation details`), venue tests optional.
- Out of scope / non-goals:
  - The read/resolution path (`ResolveRecordEmailInChannel`, `ExchangeAssertion`/`TenantIdentityInChannel` lookups, `ResolveTenantChannelByEmail`-family call sites) — that is [TKT-347b](TKT-347b-read-fallback.md). This ticket MUST NOT change those resolvers beyond what is strictly needed for compilation. The full read flip is 347b's close bar.
  - Migration of pre-existing v5-bound rows — that is [TKT-347c](TKT-347c-backfill.md).
  - No wire/proto/contract change of any kind (no proto, gateway, or public API edit).
  - The B2 invite-acceptance ceremony (`apps/core/internal/authz/tenant_invite.go:257`) and `apps/core/internal/journey/founder_seed.go:145` keep the v5 derivation — they are NOT C-side audiences; the ruling covers C-side enrollment only. Flagging this boundary here so the implementer does not "helpfully" converge them.
  - ADR edits and doc-comment sync — [TKT-347d](TKT-347d-docs-residual-sync.md).
  - TKT-348's AAD referent — untouched.

### Scope boundary (interfaces consumed)

| Interface / ticket | This ticket owns | Other ticket owns |
|---|---|---|
| `DeriveAutoReleaseUserID` single source (`tenant_provider_identity.go`) | Consuming it on the write path | The derivation function itself stays byte-identical |
| `GetOrCreateUser` anchor flow (`enrollment.go:1340`, `enrollment_bun.go:184`) | Reading/reusing the tag it computes (no behavior change to the anchor write) | Anchor write semantics unchanged — ADR-025 §6 routing-only untouched |
| Read path (`ResolveRecordEmailInChannel`, `TenantIdentityInChannel`) | Nothing — compile-level adjustments only | TKT-347b (sha-first + v5 legacy fallback) |
| Pre-existing v5 rows | Nothing | TKT-347c (backfill migrator) |
| TKT-335 post-mint replacement | Reduce only if minimally possible | TKT-347b (legacy-belt or removal with recorded reason) |

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. As an anonymous visitor on a fresh email, submit an empty-requirement provider intake on a tenant (e.g. `ggwp`): `SubmitEvidence` with an empty resolved requirement set → auto-release fires (`auto_release.go:216-252`) writing row A (`users.id = DeriveAutoReleaseUserID(tenant, email_lookup)`, a `c.independent` membership, a `providers` row, a `provider_activation_outbox` row).
2. Complete the wizard password stage → enroll: the ceremony derives `tenantUserID, err := DeriveTenantUserID(uid, ch)` (`enrollment.go:1400`) and writes a SECOND tenant-local `users` row (`tenant_identity_bun.go:1119`), an `ident` row, a `c.consumer` membership, a `consumers` party row; the anchor lands in `public.users` (`enrollment_bun.go:236`).
3. Inspect the tenant schema: two `users` rows for one human — row A (sha id, no ident) and row B (v5 id, with ident). `ON CONFLICT (id)` can never converge them.
4. The consumer `/auth/register` path reproduces the same class: a plain consumer enrollment writes only row B today — the sha derivation is never bound for it, which is the asymmetry the ruling removes.

**Expected:** every NEW C-side enrollment binds ONE sha-derived id — `ident.user_id`, the `users` row, the `memberships` row, and the `consumers` party row all carry `DeriveAutoReleaseUserID(tenant, tag)` — for both audiences under one rule (the 2026-11-10 ruling).

**Actual:** the ceremony binds the v5 anchor-derived id (`DeriveTenantUserID(anchorID, ch)`) for both audiences; the provider population therefore accumulates the duplicate row A/row B pair, and consumers get a v5 id that diverges from the sha derivation the auto-release converged on.

**Reproduces on:** dev stack, 2026-11-09 live trace (tenant `ggwp`) recorded on the parent and in [TKT-335 §Live re-diagnosis](TKT-335-independent-login-derivation.md); citations verified against HEAD on 2026-11-10.

**The fix** — steps taken, with `file:line`: replace the v5 derivation at `apps/core/internal/authz/enrollment.go:1400-1404` with `DeriveAutoReleaseUserID(ch.TenantID.String(), tag)` where `tag` is the blind-index tag the anchor flow already computed for the enrollment email (thread it out of the anchor lookup rather than re-deriving it); confirm `ensureTenantIdentityTx` (`tenant_identity_bun.go:1066`, inserts at `:1119-1154`) writes every row with `req.UserID` unchanged (no row-content change beyond the id); leave the read path untouched (347b); remove or reduce the now-dead v5 call site on the write path. The production-code change is small but sits on the auth/identity boundary — per the bugfix rule it takes the **FULL QA-stage code review** regardless of line count (any size touching auth/authz takes the full review). No implementation lands before the draft pre-flight loop accepts this ticket.

## Implementation details

- **Derivation source (single-sourced):** `DeriveAutoReleaseUserID(tenantID, emailLookup string) uuid.UUID` at `apps/core/internal/authz/tenant_provider_identity.go:39-43` — `sha256(tenantID + "\x00" + emailLookup)`, first 16 bytes as the UUID. No new derivation, no second discipline. The `emailLookup` argument is the blind-index tag (`email_lookup`), exactly the value the auto-release writer binds.
- **Tag threading:** the enroll path already blind-indexes the email for the anchor flow (`GetOrCreateUser` — `enrollment.go:1340` → `enrollment_bun.go:184`; the Bun insert at `:236`). The fix threads the SAME normalized-email HMAC tag from that step into the ceremony derivation (or recomputes it via the same indexer the anchor read used — either is acceptable ONLY if it is the same function and same normalized input). A re-implemented tag derivation is a contract fork and is rejected.
- **Row identity contract (all four writes, one id):** `users` (INSERT `ON CONFLICT (id) DO NOTHING` unchanged), `ident` (bound to the sha id; `ident.user_id` UNIQUE gives first-ceremony-wins — re-clicks converge, no double enroll), `memberships` (role from the bound audience — `c.consumer` / `c.independent` unchanged), `consumers` party row. No other columns change. Row A for provider intake and post-ruling consumer identities converge on ONE derivation by construction.
- **Anchor read retained:** `GetOrCreateUser` still runs (anchor is routing-only per ADR-025 §6); the anchor row is still written once at enroll finish (`enrollment_bun.go:236`). Only the id binding changes. ADR-025 §6 is untouched.
- **`DeriveTenantUserID` on the write path:** zero call sites after this ticket. Remaining references: comments (annotation is 347d's job) and the read/legacy path (347b/347c). The grep invariant below is the close bar.
- **TKT-335 post-mint replacement:** if reducing it (collapsing the sha-row branch) is a minimal, compiling change, do it in THIS ticket and record the reduction in the Decision log; if it requires touching the resolver semantics, LEAVE IT and record why — it belongs to 347b.
- **Interfaces consumed:** `TenantIdentityStore`/`BunTenantIdentityStore` (unchanged signatures); `BlindIndexer.BlindIndexEmailLookup` (existing capability, unchanged); `GetOrCreateUser` (unchanged contract; the tag is returned/threaded, not re-read). Boundary halves: 347a owns ONLY the write-path id binding; 347b owns every read/resolution behavior; 347c owns all data re-keying.
- **Failure semantics unchanged:** validation order, `ErrEnrollmentDenied` paths, and the constant-time/indistinguishable miss behavior elsewhere in the ceremony are not modified.
- **Venue:** pgtest scratch Postgres 15432 (`CSPRNG_RLS_TEST_DATABASE_URL`); heredoc venue optional for this ticket — hermetic tests are the bar; 15432 may be used for the same proofs and must be probed open first. Never 5432.
- **Verification (draft bars pinned at pre-flight; final names pinned at promotion review):**
  - Permutation matrix — (fresh consumer, fresh intake) × (bind matches sha derivation), hermetic: placeholder names `TestEnrollConsumerBindsShaDerivedUserID` / `TestEnrollIntakeBindsShaDerivedUserID`; final names + pass counts pinned at pre-flight.
  - Invariant — `rg -n 'tenantUserID, err := DeriveTenantUserID' apps/core/internal/authz/enrollment.go` → exit 1 (no v5 call on the enroll path).
  - No regression — existing `authz`, `providerjourney`, `server` suites unchanged and green.
  - No wire change — no file under `proto/` or `apps/gateway/` touched by this ticket's commits.

## Prerequisites

- Venue (optional for the hermetic bar): pgtest scratch Postgres at `localhost:15432` (DSN `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, env `CSPRNG_RLS_TEST_DATABASE_URL`) — probe open before use; if closed, record it and fall back to hermetic-only proof; never substitute 5432.
- Promotion pre-flight loop (two read-only lanes, fix→re-review, max 10 passes) MUST run before this draft is dispatched. ACs are not tickable until it accepts.

## Plan

1. **PM cut** (this slice): file this ticket, mirror parent map/index/session, gates green, one atomic commit `Refs: TKT-347`. No code.
2. **Promotion pre-flight** on this draft (max 10 passes); pin final test names + pass counts; a failure is REQUESTED-CHANGES, not a dispatch.
3. **Implement** the binding change per `## Implementation details` (backend-dev); venue proof for both audiences; record the executed bar + any TKT-335 reduction decision in the Decision log in the same change as the landing commit(s).
4. **Handoff** line appended to the parent subticket map in the same commit as this ticket's close evidence (next: TKT-347b or TKT-347c — parallel-by-default with 347b; 347c needs both).
5. QA gate (owner: testing + QA agents + team lead): run the scoped suite with coverage (`cd apps/core && go test ./internal/authz/ ./internal/providerjourney/ ./internal/server/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), static analysis (`go vet ./internal/authz/ ./internal/providerjourney/ ./internal/server/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit` (full review mandatory: auth/identity derivation boundary).
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit`; flip `Status` and mirror the README index row in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Cut TKT-347a as the **write-path** child of TKT-347: flip the enrollment ceremony binding from `DeriveTenantUserID(anchor, ch)` to `DeriveAutoReleaseUserID(tenant, tag)` for the `c.consumer` and `c.independent` audiences; `DeriveTenantUserID` stops being called on the write path (legacy read fallback → TKT-347b; data migration → TKT-347c) | The parent's 2026-11-10 universal-derivation ruling (owner user, choice A) is binding direction, not an open question; the write path is where the duplicate-row class is BORN (row B), so it is the first implementation slice. One rule for both audiences under one derivation removes the class structurally for every new enrollment; row A and post-ruling consumers converge on the existing single-sourced `DeriveAutoReleaseUserID` — no new convergence key. Lettered child per the TKT-050/TKT-125 family convention (lettered children share the parent numeric ID; uniqueness gate excludes them by design); full QA-stage code review applies regardless of line count (auth/identity derivation boundary). | Implementing read+write in one ticket — rejected: the read path carries the indistinguishability/no-oracle bars and needs the primary auth-boundary security review as its own lane; one ticket = one lane, one close bar. Leaving the write path for after the read flip — rejected: order does not constrain CLOSE (either order works — the resolver reads correctly against rows written either way), but the write path is the smaller, independently gateable half and removes new duplicate rows immediately. Extending the ruling to the B2 invite ceremony — rejected: explicitly out of the ruling's "C-side enrollment" scope; converging B2 would fork a recorded anchor-anchored regime decision without a ruling. |

## Acceptance criteria

- [ ] AC1 — **Ceremony binds the sha derivation for a fresh consumer (hermetic):** `cd apps/core && go test ./internal/authz/ -run '^TestEnrollConsumerBindsShaDerivedUserID$' -count=1 -v` exits 0 (placeholder name; final name + count pinned at pre-flight).
- [ ] AC2 — **Ceremony binds the sha derivation for a fresh intake completion (hermetic):** `cd apps/core && go test ./internal/authz/ -run '^TestEnrollIntakeBindsShaDerivedUserID$' -count=1 -v` exits 0 (placeholder name; final name + count pinned at pre-flight).
- [ ] AC3 — **No v5 call on the enroll path:** `rg -n 'tenantUserID, err := DeriveTenantUserID' apps/core/internal/authz/enrollment.go` exits 1 (zero matches).
- [ ] AC4 — **Existing suites unchanged and green:** `cd apps/core && go test ./internal/authz/ ./internal/providerjourney/ ./internal/server/ -count=1` exits 0 with no previously-passing test regressed (output pasted in Verification).
- [ ] AC5 — **No wire/contract change:** the landing commit(s) touch no path under `proto/` or `apps/gateway/` (verified via `git show --name-only <sha>` per commit, pasted in Verification).
- [ ] AC6 — **Doc integrity:** `node scripts/gate-doc-integrity.mjs` exits 0 (REGRESSION 0) after this ticket's edits.
- [ ] AC7 — **FULL QA-stage code review filed:** the ticket's `## Audit` carries a `-lead` (or named reviewer) row with `grade A` or `grade A+` before `Status` flips (A floor; auth/identity boundary).

## Verification

Cut-time gates (this slice, 2026-11-10) are recorded in `## Audit` and the session log. The implementation-time verification block is pinned at promotion pre-flight and pasted here by the implementer:

```
AC1  cd apps/core && go test ./internal/authz/ -run '^TestEnrollConsumerBindsShaDerivedUserID$' -count=1 -v  → exit 0 (after implementation)
AC2  cd apps/core && go test ./internal/authz/ -run '^TestEnrollIntakeBindsShaDerivedUserID$' -count=1 -v     → exit 0 (after implementation)
AC3  rg -n 'tenantUserID, err := DeriveTenantUserID' apps/core/internal/authz/enrollment.go                     → exit 1
AC4  cd apps/core && go test ./internal/authz/ ./internal/providerjourney/ ./internal/server/ -count=1           → exit 0
AC6  node scripts/gate-doc-integrity.mjs                                                                        → REGRESSION 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | project-manager | Ticket cut: `docs/tickets/TKT-347a-write-bind.md` | draft; findings verified against HEAD at cut (enrollment.go:1340/1400, tenant_identity_bun.go:1066/1119-1154, tenant_provider_identity.go:39-43, tenant_identity.go:355/422-431, auto_release.go:206/216, tenant_invite.go:257, founder_seed.go:145); no code, no ACs ticked; execution blocked on promotion pre-flight |

## Risks / open questions

- **Hash collision between sha-derived ids** — negligible (128-bit truncated SHA-256 over distinct tenant\x00-tag inputs; the auto-release has shipped this derivation since ADR-040). Record, do not re-model live.
- **Unlinkability residual is the same class as TKT-141 F4 (v5)** — anyone holding the (tenant, email) pair can recompute the id; the anchor↔tenant mapping question was already re-scoped by the ruling. The residual re-model (sha vs v5 of equal class) is recorded HERE, not in docs — doc-comment/ADR rewording is [TKT-347d](TKT-347d-docs-residual-sync.md)'s bar.
- **TKT-348 interlock** — rows this ticket writes are sha-bound but may still be unopenable under the pending AAD ruling (the AAD referent is TKT-348's deliverable, security-owned). No claim of bundle-openability is made here.
- **First-ceremony-wins under `ident.user_id` UNIQUE** — if a human somehow enrolled twice concurrently, the losing ceremony fails at the UNIQUE constraint rather than merging; behavior unchanged from today (v5 derivation had the same UNIQUE convergence), recorded so the implementer does not "improve" it.
- **Tag threading drift** — if the anchor lookup and the ceremony derive the tag at different normalization points, the ids diverge silently for edge-case emails (case/whitespace). Mitigation pinned: reuse the indexer call site's normalized value, never re-normalize inline. Caught by AC1/AC2 (the tests bind emails with mixed case/whitespace if the implementer seeds them — pin that in pre-flight).
- **`tenant_invite.go:257` / `founder_seed.go:145` keep v5** — intentional (non-C-side); if a reviewer flags them, the answer is this Scope boundary, not a wider change.
- **Promotion pre-flight may reject the ACs as written** — that is the loop working; fix at the row, re-review, max 10 passes.

## Files touched (TKT-347a)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-347a-write-bind.md | New lettered child (this file) | — |
| docs/tickets/README.md | Index row appended (draft, P2) | — |
| docs/sessions/2026-11-10.md | Session section appended | — |
