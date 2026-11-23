<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-396 — Booking reads 502 for freshly auto-released providers — identity ceremony writes a second user row (auto-release id not in ident)

- **Type:** bugfix
- **Priority:** P0
- **Tags:** backend, booking, security
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) implementer; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`

## Goal

A provider who signs up through the empty-set auto-release path can read bookings: the JWT `sub` matches a tenant `ident.user_id`, so `ResolveIdentity` succeeds instead of returning 502 `identity_not_found`. One human/provider yields exactly one tenant `users` row, and that row's id is both the auto-release-derived id and the id written into `ident`.

## Requirements

- **R1 — Auto-release-derived id for the independent/provider ceremony.** On the auto-released independent/provider enrollment path the ceremony MUST use `authz.DeriveAutoReleaseUserID` (the shared helper) as `TenantEnrollment.UserID`, so exactly one tenant `users` row exists and `ident.user_id` equals the JWT `sub` for that caller. `Supersedes: none`. Traced by AC1, AC3, AC4.
- **R2 — Consumer path unchanged.** The consumer (and org) enrollment path MUST keep `DeriveTenantUserID(uid, ch)` byte-identically; no behavior change to consumers or org paths. `Supersedes: none`. Traced by AC2.
- **R3 — Idempotent convergence.** Replay and retry of the ceremony MUST converge through the `ON CONFLICT` / convergence reads already in `ensureTenantIdentityTx`: no second identity, no orphan row, and the users-row count unchanged on a second call. `Supersedes: none`. Traced by AC4.
- **R4 — No new persisted cross-tenant correlator.** No plaintext email and no `email_lookup` value may be written into any tenant table by this change. This is consistent with [ADR-025 §6 Shared anchor doctrine](../adr/ADR-025-tenant-isolated-identity.md#6-shared-anchor-doctrine) and [ADR-025 §8 Support correlator rule](../adr/ADR-025-tenant-isolated-identity.md#8-support-correlator-rule-normative) and with the no-stored-anchor link called `S1` in `apps/core/internal/authz/tenant_identity.go:401`; it amends no pin. `Supersedes: none`. Traced by AC8.
- **R5 — No authorization weakening.** The role stays server-bound (`c.independent`); no caller-supplied role and no caller-supplied user id may reach `TenantEnrollment.UserID` or the membership grant. Fail-closed behavior is unchanged. `Supersedes: none`. Traced by AC9.
- **R6 — No PII in logs; envelopes unchanged.** No new log record may contain a raw email, token, bearer or `email_lookup` value. No response envelope, HTTP code or gateway fixture may change. `Supersedes: none`. Traced by AC6, AC7.
- **R7 — Narrow fix.** The production change is confined to the defective ceremony derivation for the independent/provider audience plus its hermetic fixtures; no drive-by refactors, no opportunistic features, no reformatting of untouched lines. `Supersedes: none`. Traced by AC7.
- **R8 — No schema change.** This ticket touches no `apps/core/internal/models/` or `apps/core/migrations/` path and emits no tenant DDL. [Migration policy §0](../architecture/migration-policy.md#0-scope) is out of scope. `Supersedes: none`. Traced by AC7.
- **R9 — Clean toolchain and gates.** Build, vet, format, deprecation, doc-integrity and session-stamp gates must be clean for the touched paths and this ticket's lifecycle records. `Supersedes: none`. Traced by AC5.

## Background / context

Live symptom (2026-11-23, user-provided structured logs; the fingerprint was masked): `booking failure {"rpc":"booking.ResolveIdentity.ident","cause_class":"identity_not_found"}`; gRPC callers received `codes.Unavailable` / HTTP 502. This is **after** [TKT-394](TKT-394-booking-read-identity-tenant-uuid.md) (closed at `3877a893b`) fixed the slug→tenant-UUID argument; that fix is correct and remains in place.

Tenant `ggwp` is id `adc32ffc-236a-4265-a403-32f1fbc3e3b5`, schema `tenant_ggwp`. The provider caller is `tc = {UserID: 692bfe2a-cf2c-fe22-4f5a-a5d143bf1b1c, TenantID: adc32ffc-…, Roles:[c.independent]}`; the consumer caller `{UserID: 4f599096-3a1e-507e-a9d2-ab3993eb445d, TenantID: adc32ffc-…, Roles:[c.consumer]}` resolved fine because its id **is** in `ident`.

A read-only probe of the durable cluster (port 5432, read-only) showed `692bfe2a…` present in `tenant_ggwp.users.id`, `tenant_ggwp.providers.user_id` (providers.id `1ab27545-e740-47f9-8ae9-79fb4068e9b7`, slug `p_692bfe2acf2c`, status active) and `tenant_ggwp.memberships.user_id` (role `c.independent`), but **absent from `tenant_ggwp.ident`**. `4f599096…` appears in `users.id`, `ident.user_id`, `consumers.user_id` and `memberships.user_id`.

Root cause — two derivations, two user rows:

- `apps/core/internal/authz/tenant_provider_identity.go:39` `DeriveAutoReleaseUserID(tenantID, emailLookup) = uuid.FromBytes(sha256(tenantID + "\x00" + emailLookup)[:16])` (version nibble `f`). `apps/core/internal/providerjourney/auto_release.go:166` delegates to it; `:206` `userID := DeriveAutoReleaseUserID(...)`; `autoReleaseInsertUserSQL` (`:73`), `autoReleaseInsertMembershipSQL` (`:79`) and `autoReleaseInsertProviderSQL` (`:85`) write `users`, `memberships(user_id, c.independent)` and `providers(user_id)` — no `ident` row. Auto-release is invoked from `apps/core/internal/providerjourney/evidence.go` inside `SubmitEvidence`.
- Separately, `apps/core/internal/authz/enrollment.go:1455` `tenantUserID, err := DeriveTenantUserID(uid, ch)` (v5, defined at `apps/core/internal/authz/tenant_identity.go:422`) sets `TenantEnrollment.UserID` at `:1465`, and `apps/core/internal/authz/tenant_identity_bun.go:1144` (`insertTenantUserSQL, req.UserID`) plus `:1147` (`insertTenantIdentSQL`) write a **second** `users` row and the `ident` row under the v5 id.
- Therefore the JWT `sub`, minted from the auto-release id, never matches the `ident` row keyed by the v5 id. `apps/core/internal/server/booking_wiring.go:80` queries `ident` with `Where("user_id = ?", sub)` unconditionally — correct for the contract that `sub` must be an `ident.user_id` — so the fix belongs in the ceremony, not in that lookup.

There is already a precedent for the chosen re-derivation: `apps/core/internal/authz/tenant_provider_identity.go:78` `TenantProviderIdentityForEmailInChannel` calls `DeriveAutoReleaseUserID(ch.TenantID.String(), tag)` at `:90` to find the auto-released grant.

[TKT-397](TKT-397-booking-mapper-401-409-status-gap.md) owns the separate 401/409 mapper gap.

## Scope

- In scope:
  - The enrollment ceremony's user-id derivation for the independent/provider (auto-released) audience, switching that branch to the shared `authz.DeriveAutoReleaseUserID` helper.
  - Hermetic fixtures under `apps/core/internal/authz/` proving one `users` row, `ident.user_id` equal to the auto-release-derived id, membership `c.independent`, replay convergence, and derivation equality.
  - The narrow production change at `apps/core/internal/authz/enrollment.go:1455`/`:1465`, with the consumer/org branch byte-identical.
- Out of scope / non-goals:
  - Booking read identity resolution: `apps/core/internal/server/booking_wiring.go:80` and its `ResolveIdentity` contract are untouched. Changing that lookup would mask the ceremony defect and weaken the identity contract.
  - Gateway, `apps/web`, `apps/web-e2e`, proto, domain error constructors, and the TKT-394 fix: none are edited here. The 401/409 mapper gap is [TKT-397](TKT-397-booking-mapper-401-409-status-gap.md).
  - Schema, models, migrations and tenant DDL: per [migration policy §0](../architecture/migration-policy.md#0-scope) this ticket's diff touches no `apps/core/internal/models/` or `apps/core/migrations/` path.
  - Persisting or threading a cross-RPC correlator: no new tenant column, no new table, no plaintext email or `email_lookup` write (R4).
- Interface boundaries consumed:
  - `authz.DeriveAutoReleaseUserID` (`tenant_provider_identity.go:39`) — owned by authz, already shared; this ticket only calls it from the ceremony. The helper's body is not edited.
  - `authz.DeriveTenantUserID` (`tenant_identity.go:422`) — owned by authz; this ticket **consumes it unchanged on the consumer/org branch** and does not edit it.
  - `TenantIdentityStore.EnsureIdentity` / `ensureTenantIdentityTx` (`tenant_identity_bun.go:1144,1147`) — owned by authz; this ticket supplies the correct input id and changes no writer, no `ON CONFLICT` clause and no SQL.
  - `booking.CallerIdentityResolver` / `ResolveIdentity` — owned by booking; this ticket does not consume, edit or compensate for it.

## Reproduction

**Steps to reproduce**

1. At a HEAD that includes the closed TKT-394 fix (`3877a893b`), use tenant `ggwp` (`adc32ffc-236a-4265-a403-32f1fbc3e3b5`).
2. Drive the anonymous empty-set provider intake (`SubmitEvidence` on an empty resolved requirement set, `apps/core/internal/providerjourney/evidence.go`) for an email whose blind tag is the `email_lookup` input; this auto-releases a provider with user id `DeriveAutoReleaseUserID(tenantID, tag)` and writes `users` / `memberships(c.independent)` / `providers` but no `ident` row.
3. Complete the enrollment ceremony (PutRecord) for the same human; the ceremony writes a **second** `users` row plus an `ident` row under `DeriveTenantUserID(uid, ch)`.
4. Present the JWT minted for the auto-released caller (`sub = 692bfe2a-cf2c-fe22-4f5a-a5d143bf1b1c`, `Roles:[c.independent]`) and issue a booking read, e.g. `GET /v1/bookings`.
5. Observe the structured failure log and the gRPC/HTTP status.

**Expected:** the ceremony reuses the auto-release-derived id; exactly one `users` row holds it; `ident.user_id` equals the JWT `sub`; `ResolveIdentity` succeeds and the booking read returns `200` with a bookings array.

**Actual:** `booking failure {"rpc":"booking.ResolveIdentity.ident","cause_class":"identity_not_found"}` and `codes.Unavailable` / HTTP 502. The `sub` (`692bfe2a…`, auto-release id) has no `ident` row; the `ident` row belongs to the v5 id. The consumer caller (`4f599096…`) succeeds because its id is in `ident`.

**Reproduces on:** local dev stack / durable-cluster read-only probe, 2026-11-23, HEAD `3877a893b`.

**The fix** (to land under `Refs: TKT-396`; line numbers at HEAD `3877a893b`):

- `apps/core/internal/authz/enrollment.go:1455` — replace the unconditional `tenantUserID, err := DeriveTenantUserID(uid, ch)` on the auto-released independent/provider audience with the shared derivation `DeriveAutoReleaseUserID(ch.TenantID.String(), tag)`, where `tag` is the same server-derived blind-index `email_lookup` tag the release used; keep `DeriveTenantUserID(uid, ch)` byte-identical for the consumer and org branches. `TenantEnrollment.UserID` at `:1465` then carries the auto-release id. If the tag is not available at this seam, stop and record the missing input in the Decision log — do not invent new persisted state (R4).
- `apps/core/internal/authz/tenant_identity_bun.go:1144,1147` and `apps/core/internal/providerjourney/auto_release.go:166,206` — **unchanged**; convergence (`ON CONFLICT (id) DO NOTHING`, `insertTenantIdentSQL`) and the shared helper already exist. The defect is the input id, not the writer.
- `apps/core/internal/server/booking_wiring.go:80` — **unchanged**; no fallback lookup is added.
- Add `apps/core/internal/authz/enrollment_auto_release_identity_test.go` with `TestIndependentEnrollmentReusesAutoReleaseUserID` and `TestIndependentEnrollmentReplayConverges`.

No response-body, envelope, schema or migration change is part of this fix.

## Implementation details

- The ceremony branch is selected by the existing audience/role already used at `enrollment.go:1476` (`req.Audience == AudienceOrgProvider` is the org branch); the independent/provider auto-release branch is the one that must derive with `DeriveAutoReleaseUserID`. The role remains server-bound `c.independent` — no request field supplies it (R5).
- The tag passed to `DeriveAutoReleaseUserID` is the server-side blind-index `email_lookup` tag, never plaintext. It is the same value the release used at `auto_release.go:206`; derive it from the ceremony's already-authenticated bound email / login identifier. Do not add a column to carry it (R4).
- Hermetic fixture `apps/core/internal/authz/enrollment_auto_release_identity_test.go`:
  - `TestIndependentEnrollmentReusesAutoReleaseUserID` computes `wantID := DeriveAutoReleaseUserID(tenantID.String(), tag)`, runs auto-release then enrollment against an in-memory store pair, and positively asserts `require.Equal(t, wantID, ident.UserID)` and `require.Equal(t, wantID, users[0].ID)` plus `require.Len(t, users, 1)` and membership role `c.independent`. A `require.NoError`-only test does not satisfy R1.
  - The test is a single function with **no `t.Run` subtests**, so exactly one `--- PASS:` line exists (keeps the AC1 count guard exact).
  - `TestIndependentEnrollmentReplayConverges` calls the ceremony twice with the same inputs and asserts the users-row count is unchanged after the second call (positive `require.Equal` on the count), proving R3.
- Interface boundaries: this ticket consumes `authz.DeriveAutoReleaseUserID`, `authz.DeriveTenantUserID` and `TenantIdentityStore.EnsureIdentity` without editing their declarations or bodies; it edits only the ceremony's choice of input id and adds fixtures. `booking.*` and providerjourney production code are not edited.
- Commit discipline: stage this ticket's slice with explicit pathspec (`git add -- <paths>`), never a blanket add, because the shared tree carries many foreign modifications. Verify the staged diff contains only the ceremony derivation change and the new fixture. Landing commits carry `Refs: TKT-396`.

## Plan

1. Promotion gate first: the Supervisor's two read-only pre-flight lanes execute every AC bar and return ACCEPT at one HEAD; this document-only cut is not authorization to implement. Dispatch remains the user's explicit ruling.
2. Implementer: apply the narrow ceremony derivation change at `enrollment.go:1455`/`:1465` and add `enrollment_auto_release_identity_test.go`; commit atomically under `Refs: TKT-396` with explicit pathspec.
3. Testing agent: run AC1, AC2, AC3 and AC4 with coverage (`cd apps/core && go test ./internal/authz -coverprofile=coverage.out -run …`, `go tool cover -func=coverage.out`), paste outputs into `## Verification`.
4. QA agent: run the AC5 static/toolchain gates and the AC6–AC9 static guards.
5. Team lead: perform the QA-stage code review on the committed slice (seven criteria, `A` floor, never the implementer) and file the per-criterion findings and grade in `## Audit`. This fix touches auth/authz and identity, so the full review is required regardless of the production line count.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage, run static analysis (`go vet ./...`), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-23 | Cut as a narrow P0 bugfix, separate from the closed TKT-394 | The root cause is a second identity written by the enrollment ceremony, not the slug/UUID argument TKT-394 fixed; a new ticket keeps the defective path reviewable and leaves the closed ticket intact. P0 matches the index band "an auth path failing for a real population, live now". | Reopening TKT-394 (rejected: closed, different code path); P1 (rejected: a live auth failure for auto-released providers is an active breach band, not a mere wrong-answer defect). |
| 2026-11-23 | Re-derive in the ceremony with the shared `authz.DeriveAutoReleaseUserID`, per the user's 2026-11-23 ruling | `SubmitEvidence` (auto-release) and `Enroll` (PutRecord) are separate RPCs with no shared call frame, so there is no return value to thread. Re-deriving from the same server inputs is an established precedent at `tenant_provider_identity.go:90` (`TenantProviderIdentityForEmailInChannel`). No new state is created, so the ADR-025 correlator rule is untouched. | Persisting the auto-release id as a cross-RPC field (rejected: new persisted correlator, violates R4/ADR-025 §6/§8); threading a return value (rejected: no shared call frame across two RPCs); hashing differently in the ceremony (rejected: would create a third identity). |
| 2026-11-23 | Do not change `booking_wiring.go:80` `ResolveIdentity` | The lookup correctly implements the contract that the JWT `sub` must be an `ident.user_id`. A fallback that also reads memberships would make the reproduction pass while the two-user-row cause survives — a symptom patch. | Fallback membership lookup in booking (rejected: symptom patch, weakens the identity contract, out of scope); changing the `Where("user_id = ?", sub)` predicate (rejected: contract drift for every caller). |
| 2026-11-23 | Tags `backend, booking, security` (not `auth`/`identity`) | The README taxonomy's closed 15-tag list has neither `auth` nor `identity`; `security` is the canonical identity/authz-adjacent tag. Max 3 tags honored. | `auth` / `identity` (rejected: not in the canonical taxonomy); dropping `security` (rejected: loses the authz nature that drives the full code review). |
| 2026-11-23 | All requirements carry `Supersedes: none`; ADR-025 pins are confirmed consistent, not amended | Reading [ADR-025](../adr/ADR-025-tenant-isolated-identity.md): §1 isolates C-side identity per tenant, §6 keeps `email_lookup` only in the public anchor, §8 forbids persisted cross-tenant correlators, and the code comment at `tenant_identity.go:401` names the no-stored-anchor link `S1`. This fix strengthens those rules (one identity, no new correlator); it contradicts, narrows, widens and re-routes none of them. | Recording an ADR amendment (rejected: there is no pin to supersede — inventing one would corrupt the ADR record); omitting the ADR reading (rejected: the task requires confirming whether a pin is touched). |
| 2026-11-23 | Migration policy §0 explicitly out of scope | The fix changes only which existing derived id the ceremony supplies; it adds no column, table, constraint or DDL and touches no `models/` or `migrations/` path. | Running the Go-first chain (rejected: no schema change exists to migrate). |
| 2026-11-23 | Hermetic fixtures assert positive identity values, not `NoError` only; every AC is fail-closed | The promotion loop executes AC bars mechanically, so a missing fixture or a zero-test run must make the guard fail. Positive `require.Equal` on ids/counts proves the one-identity property; PASS-count and source-existence guards prove the test really ran. | `NoError`-only assertions (rejected: green when no identity is checked); unguarded `-run` selectors (rejected: Go exits 0 on "no tests to run"). |
| 2026-11-23 | Draft cut only — no status flip, AC tick, session append or dispatch | The Supervisor owns the later draft-ticket pre-flight, promotion and dispatch. The session file `docs/sessions/2026-11-23.md` is an active shared file; appending here is an interleave hazard. | Flipping to `open`/`done` or ticking ACs now (rejected: gates not run); appending to the session file (rejected: shared-file interleave; precedent TKT-395). |
| 2026-11-23 | Pass-1 technical pre-flight fix: scope AC6/AC8/AC9 `ADDED` to `apps/core` and add an AC3 helper-assignment guard | Both read-only technical lanes returned HOLD solely on unmeetable grep counts: at HEAD `998f37e5` AC8's added-line grep printed `1` (required `0`) and AC9's printed `2` (required `0`), while AC6 printed `0`. Root cause: the ticket-cut commit `a9642a32` permanently carries the `Refs: TKT-396` footer and its own added ticket prose contains the regex literals and reproduction text (`email_lookup`, `req.UserID`, `INSERT ... email`), so it self-matches the guards regardless of implementation. Adding `-- 'apps/core'` to the inner `git show` excludes that docs-only commit from `ADDED` while `test -n` still fails closed on an empty diff; AC3 now also requires `wantID` to be assigned from `DeriveAutoReleaseUserID(`. Status stays `draft`, no AC ticked, no code or other ticket text touched. | Rewording the regexes (rejected: fragile, the self-match can reappear after any prose edit); dropping AC6/AC8/AC9 (rejected: removes the R4/R5/R6 enforcement); raising the expected counts to `1` and `2` (rejected: masks the defect and pins the ticket-cut prose as an accepted match). |
| 2026-11-23 | **Draft → open auto-promotion** — pass-2 pre-flight returned ACCEPT from both read-only lanes at HEAD `6b38c84d` (technical ACCEPT; lifecycle 13/13 ACCEPT); `Status` and the README index status cell flip to `open` in this commit as the flip's record; ACs stay unticked and implementation dispatch is a separate user ruling | Both lanes re-read the ticket at the single HEAD `6b38c84d` and returned ACCEPT. Pass history: pass 1 — both read-only technical lanes returned HOLD on class-3 (unmeetable) AC bars, because the ticket-cut commit `a9642a32` permanently carries the `Refs: TKT-396` footer and its own added prose self-matched the AC6/AC8/AC9 added-line greps; the fix landed at `f37bedb6` (AC6/AC8/AC9 added-line guards re-scoped with a `-- apps/core` pathspec so the docs-only cut commit is excluded while `test -n` still fails closed on an empty diff, and AC3 gained a fail-closed guard requiring `wantID` to be assigned from `DeriveAutoReleaseUserID(`). Pass 2 — both lanes re-read the amended ticket and returned ACCEPT (technical ACCEPT; lifecycle 13/13 ACCEPT) at HEAD `6b38c84d`, with every AC pass bar executed. Under the standing **2026-11-14 draft→open auto-promotion ruling (TKT-258 lineage)**, all-ACCEPT at one HEAD flips `Status: draft → open` in the same commit as its record, with the README index row mirrored and no separate dispatch instruction required. Non-blocking disclosure (reports-only — do NOT act): the doc-integrity coverage probe records "no session section names the ticket" for this ticket's committed slices; that probe is a reporting-only lower bound and this flip neither appends a session section nor treats the observation as a gate. Prior decision rows remain byte-identical (append-only). | Holding at `draft` pending a separate flip instruction (rejected — the 2026-11-14 ruling flips automatically on all-ACCEPT at one HEAD); ticking any AC or dispatching the build in this commit (rejected — ACs stay unticked until close and dispatch is the user's separate ruling); mirroring the status cell without the README row edit (rejected — the flip rule requires the index mirror); rewriting or padding any prior decision row (rejected — append-only, supersede by addition only); acting on the coverage-probe disclosure (rejected — reports-only, no gate, no session append in a flip commit). |

## Acceptance criteria

- [ ] **AC1 — One tenant user and a matching ident row after auto-release then enrollment (R1).** Pass bar: `mkdir -p tmp && (cd apps/core && go test ./internal/authz -run '^TestIndependentEnrollmentReusesAutoReleaseUserID$' -count=1 -v) 2>&1 | tee tmp/tkt396-enrollment-identity.out` → the capture shows exactly one `--- PASS: TestIndependentEnrollmentReusesAutoReleaseUserID` followed by `ok`. FAIL-CLOSED GUARDS: (1) `grep -cE '^[[:space:]]*--- PASS: TestIndependentEnrollmentReusesAutoReleaseUserID' tmp/tkt396-enrollment-identity.out` → prints `1` (any other count fails); (2) `grep -qF 'func TestIndependentEnrollmentReusesAutoReleaseUserID' apps/core/internal/authz/enrollment_auto_release_identity_test.go` → exit 0 (the named fixture exists); (3) `grep -cF 't.Run(' apps/core/internal/authz/enrollment_auto_release_identity_test.go` → prints `0` (no subtests, so guard (1) stays exact). The fixture MUST contain positive assertions `require.Equal(t, wantID, ident.UserID`, `require.Equal(t, wantID, users[0].ID` and `require.Len(t, users, 1` — verify with `grep -qF 'require.Equal(t, wantID, ident.UserID' apps/core/internal/authz/enrollment_auto_release_identity_test.go` → exit 0. A `NoError`-only fixture fails this AC.
- [ ] **AC2 — Consumer derivation path unchanged (R2).** Pass bar: `mkdir -p tmp && (cd apps/core && go test ./internal/authz -run '^TestDeriveTenantUserIDProperties$' -count=1 -v) 2>&1 | tee tmp/tkt396-consumer-derivation.out` → the capture shows one `--- PASS: TestDeriveTenantUserIDProperties` followed by `ok`. FAIL-CLOSED GUARDS: `grep -cE '^[[:space:]]*--- PASS: TestDeriveTenantUserIDProperties' tmp/tkt396-consumer-derivation.out` → prints `1`; `grep -qF 'func TestDeriveTenantUserIDProperties' apps/core/internal/authz/tenant_identity_test.go` → exit 0. The fixture at `tenant_identity_test.go:222` already exists at HEAD `3877a893b`; a renamed or removed test makes both guards fail.
- [ ] **AC3 — Derivation equality is asserted inside AC1's fixture (R1).** Pass bar: `grep -qF 'require.Equal(t, wantID, ident.UserID' apps/core/internal/authz/enrollment_auto_release_identity_test.go` → exit 0, and `grep -qF 'DeriveAutoReleaseUserID(' apps/core/internal/authz/enrollment_auto_release_identity_test.go` → exit 0, and `grep -qE 'wantID[[:space:]]*:=[[:space:]]*DeriveAutoReleaseUserID\(|wantID[[:space:]]*=[[:space:]]*DeriveAutoReleaseUserID\(' apps/core/internal/authz/enrollment_auto_release_identity_test.go` → exit 0 (the fixture must actually assign `wantID` from the helper, not merely mention its name; fail-closed — a missing assignment fails the bar), and AC1's capture `grep -cE '^[[:space:]]*--- PASS: TestIndependentEnrollmentReusesAutoReleaseUserID' tmp/tkt396-enrollment-identity.out` → prints `1`. These prove the id asserted against `ident.user_id` is the shared auto-release derivation for the same (tenant, tag) inputs, not merely any id, and that `wantID` is assigned from the helper rather than just named.
- [ ] **AC4 — Replay converges with no second user row (R3).** Pass bar: `mkdir -p tmp && (cd apps/core && go test ./internal/authz -run '^TestIndependentEnrollmentReplayConverges$' -count=1 -v) 2>&1 | tee tmp/tkt396-replay.out` → one `--- PASS: TestIndependentEnrollmentReplayConverges` followed by `ok`. FAIL-CLOSED GUARDS: `grep -cE '^[[:space:]]*--- PASS: TestIndependentEnrollmentReplayConverges' tmp/tkt396-replay.out` → prints `1`; `grep -qF 'func TestIndependentEnrollmentReplayConverges' apps/core/internal/authz/enrollment_auto_release_identity_test.go` → exit 0; `grep -qF 'require.Equal' apps/core/internal/authz/enrollment_auto_release_identity_test.go` → exit 0 (positive count assertion present).
- [ ] **AC5 — Toolchain and gates clean (R9).** Pass bar, in order: `cd apps/core && go build ./... && go vet ./...` → exit 0; from repo root `PSET=$(git log --format='%H' --grep='Refs: TKT-396' | while read s; do git show --pretty=format: --name-only "$s"; done | grep '\.go$' | sort -u); test -n "$PSET" && printf '%s\n' "$PSET" | xargs -r gofmt -l` → exit 0 and prints nothing (the `test -n` makes an empty path set fail closed); `bash scripts/gate-go-deprecated.sh` → exit 0; `node scripts/gate-doc-integrity.mjs` → exit 0 with `REGRESSION=0` (HISTORICAL-DISCLOSED reported, never rewritten); `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs` → exit 0 each. No gate is waived.
- [ ] **AC6 — No raw PII/token in added log lines; envelopes byte-identical (R6).** Pass bar: `ADDED=$(git log --format='%H' --grep='Refs: TKT-396' | while read s; do git show --pretty=format: --unified=0 "$s" -- 'apps/core'; done | grep -E '^\+[^+]' || true); test -n "$ADDED" && printf '%s\n' "$ADDED" | grep -icE 'fmt\.Print|logger?\..*(email|token|bearer)|log[A-Za-z]*\([^)]*(email|token|bearer)'` → prints `0`. The `test -n` makes an empty diff fail closed. Gateway fixtures are **N/A**: AC7 proves zero `apps/gateway/` paths land, so no envelope, HTTP-code or fixture byte can change; there is no `git diff --exit-code` gateway fixture to run for this ticket. The `-- apps/core` pathspec excludes the ticket-cut commit's own added text from `ADDED`; that commit permanently carries `Refs: TKT-396`, and without the pathspec its regex literals and reproduction prose self-match this guard, so the count can never reach 0.
- [ ] **AC7 — Only the allowed path set lands (R6, R7, R8).** Pass bar: `PSET=$(git log --format='%H' --grep='Refs: TKT-396' | while read s; do git show --pretty=format: --name-only "$s"; done | sort -u); test -n "$PSET"; printf '%s\n' "$PSET" | grep -cE '(^|/)(apps/web|apps/web-e2e)/|\.proto$|apps/core/migrations/|apps/core/internal/models/|apps/gateway/'` → prints `0`; and `printf '%s\n' "$PSET" | grep -vE '^apps/core/internal/(authz|providerjourney)/|^docs/tickets/|^docs/sessions/' | grep -c .` → prints `0`. Both directions are checked (nothing barred, nothing outside the allowlist) and the `test -n` makes an empty set fail closed.
- [ ] **AC8 — No new plaintext email / email_lookup write (R4).** Pass bar: `ADDED=$(git log --format='%H' --grep='Refs: TKT-396' | while read s; do git show --pretty=format: --unified=0 "$s" -- 'apps/core'; done | grep -E '^\+[^+]' || true); test -n "$ADDED" && printf '%s\n' "$ADDED" | grep -icE '(INSERT|UPDATE|VALUES|SET)[^;]*(email_lookup|email)'` → prints `0`. The `test -n` makes an empty diff fail closed. ADR-025 §6/§8 and the `S1` no-stored-link comment at `tenant_identity.go:401` remain byte-unchanged by this path set (AC7). The `-- apps/core` pathspec excludes the ticket-cut commit's own added text from `ADDED`; that commit permanently carries `Refs: TKT-396`, and without the pathspec its regex literals and reproduction prose self-match this guard, so the count can never reach 0.
- [ ] **AC9 — Role and user id stay server-bound (R5).** Pass bar: `grep -qF 'DeriveAutoReleaseUserID(' apps/core/internal/authz/enrollment.go` → exit 0 (the ceremony calls the shared server-input helper), and `ADDED=$(git log --format='%H' --grep='Refs: TKT-396' | while read s; do git show --pretty=format: --unified=0 "$s" -- 'apps/core'; done | grep -E '^\+[^+]' || true); test -n "$ADDED" && printf '%s\n' "$ADDED" | grep -icE 'req\.(UserID|Role)|request\.(UserID|Role)|FromRequest|caller_supplied'` → prints `0`. The `c.independent` role assignment in `auto_release.go:219` is unchanged by the AC7 path allowlist. The `-- apps/core` pathspec excludes the ticket-cut commit's own added text from `ADDED`; that commit permanently carries `Refs: TKT-396`, and without the pathspec its regex literals and reproduction prose self-match this guard, so the count can never reach 0.

## Verification

Commands to execute at close (not yet run at cut — Status is `draft`, every AC box unticked):

```
mkdir -p tmp && (cd apps/core && go test ./internal/authz -run '^TestIndependentEnrollmentReusesAutoReleaseUserID$' -count=1 -v) 2>&1 | tee tmp/tkt396-enrollment-identity.out
grep -cE '^[[:space:]]*--- PASS: TestIndependentEnrollmentReusesAutoReleaseUserID' tmp/tkt396-enrollment-identity.out  → 1
(cd apps/core && go test ./internal/authz -run '^TestDeriveTenantUserIDProperties$' -count=1 -v)  → one --- PASS + ok
(cd apps/core && go test ./internal/authz -run '^TestIndependentEnrollmentReplayConverges$' -count=1 -v)  → one --- PASS + ok
cd apps/core && go build ./... && go vet ./...  → exit 0
bash scripts/gate-go-deprecated.sh  → exit 0
node scripts/gate-doc-integrity.mjs  → exit 0, REGRESSION=0
node scripts/gate-session-stamp-order.mjs && node scripts/gate-session-stamp-future.mjs  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

Rows are filed here by the owning agents as each gate runs; the doc-integrity gate is the final read-only gate and sits immediately above the close verdict. No rows exist at cut.

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Files touched (TKT-396)

| File | Date | Commit |
| ---- | ---- | ------ |
| <path> | <YYYY-MM-DD> | <short SHA> |

## Risks / open questions

- The exact local variable carrying the server-derived blind tag at `enrollment.go:1455` must be confirmed by the implementer; if it is not in scope there, stop and record the missing input in the Decision log rather than inventing persisted state (R4).
- P0 reflects a live auth failure for auto-released providers; priority changes sequence, never evidence — no AC is skippable and the full A-floor review is required because the path is auth/authz and identity.
- The shared tree carries many foreign modifications. The implementer owns committing only this ticket's slice under `Refs: TKT-396` by explicit pathspec; no other lane's work is staged, reverted or amended.
- Draft cut only: the Supervisor's pre-flight, promotion and user dispatch are separate later steps; this ticket does not authorize implementation.
