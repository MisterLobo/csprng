<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Independent login derivation restores c.independent (TKT-334 follow-up fix)

- **Type:** bugfix
- **Priority:** P2
- **Tags:** authz, provider-journey, login
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** backend-dev (implementer); backend-qa (testing); backend-lead (QA code review + close)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

An independent provider whose tenant-local membership row already
exists can log in and receive a Core JWT carrying `c.independent`
(derived server-side from that membership row), so
`GetProviderProfile` / `SaveProviderProfile` authorize instead of
returning 403 `provider role required` (TKT-334). The
`x-enroll-audience` header is removed entirely (user rulings
2026-11-09): no client-presented audience hint is sent, forwarded, or
consumed anywhere in the provider path. This is the onboarding-lane
root-cause fix TKT-334 handed off, verifiable against TKT-334's
`TestProfileCarrier_GetWizardRoleLegs`.

## Background / context

TKT-334 (commit `34122fe9`) certified the GET path and `authorize()`
correct and located the defect in login-time JWT role derivation: the
wizard JWT carries consumer-shaped `roles[]`. Enrollment with audience
`independent` creates the grant in the deterministic `ind_<providerID>`
scope (`enrollment.go:1239-1262`, role `RoleIndependent` at
`enrollment.go:1261`, ceremony `ensureTenantIdentityTx` at
`tenant_identity_bun.go:1040`). But a channel-less login derives its
channel from `CSPRNG_DEFAULT_APP_SLUG` only
(`resolveRequestChannelOrDefault`, `tenant_channel_wire.go:148-200`;
`resolveRequestChannel`, `tenant_channel_wire.go:69-93`), i.e. the
consumer tenant. The `ind_` scope has no directory row by design
(`tenant_channel.go:235-245`), so no login leg ever addresses it:
leg 1 (`GetRecord` email arm, `enrollment_wiring.go:766-799`) misses in
the default tenant and falls through to the B1 arm (dummy miss); leg 2
(`ExchangeAssertion`, `auth_grpc.go:202-213`) mints for the default
tenant (consumer roles for a dual-enrolled human, generic denial
otherwise). The grant is dropped at channel derivation, not in the
role read — `tenantActiveRoles` (`tenant_identity_bun.go:1156`) and
`deriveTenancyFor` (`mint.go:757`) return it faithfully once the
`ind_` channel is addressed.

## Scope

- In scope:
  - restore `c.independent` in login-time JWT derivation on the
    derived-channel (channel-less) login legs only — verifier read
    (`enrollment_wiring.go` GetRecord email arm) and JWT mint
    (`auth_grpc.go` ExchangeAssertion) — by falling back to the human's
    deterministic `ind_` scope channel (`scopeForAnchor`,
    `enrollment.go:296`) when the default-slug channel misses. Plus the
    exported channel constructor it needs and covering tests.
  - remove `x-enroll-audience` entirely (user ruling 2026-11-09): web
    send (`apps/web/src/lib/auth/api.ts`, wizard component), gateway
    allowlist/forwarding (`main.ts`, auth + provider-journey
    controllers/services/backends), Core metadata consumption
    (`enrollment_wiring.go` audience parsing). The principal role is
    derived server-side from the tenant-local membership row,
    fail-closed if absent. Core derives the enrollment branch
    server-side instead: a presented invite token selects the org
    path (role binds from the invite row); no token is the consumer
    register path, untouched.
- Out of scope / non-goals: `authorize()` relaxation (rejected in
  TKT-334: any consumer could then read a provider profile); presented
  channels (a peer-named tenant stays authoritative, never falls back —
  ADR-025:111); B1/operator login; TKT-125 family (never reopened);
  tenant-journey; enrollment replay semantics; the `Enroll` unit's
  `Audience` field itself (server-side API, still used by direct
  callers and unit tests — only the wire header is removed).

| Interface | This ticket | Owner |
| --------- | ----------- | ----- |
| Channel-less login legs (GetRecord email arm, ExchangeAssertion) | Add `ind_` fallback on derived channel only | this ticket |
| `x-enroll-audience` wire (web send, gateway forward, Core consume) | Delete entirely; branch derived server-side | this ticket |
| Presented `tenant_id` channel resolution | Does not own | TKT-191 (unchanged) |
| `GetProviderProfile` / `authorize()` | Does not own | provider-journey / TKT-334 (unchanged) |
| `scopeForAnchor` derivation | Consumes; adds exported `IndependentChannel` beside it | this ticket (constructor only) |

## Reproduction

**Steps to reproduce**

1. Enroll `solo@example.com` with `Audience: AudienceIndependent`
   (hermetic: a direct `authz.Enroll` call with the default hook — the
   wire audience header no longer exists, so the unit call stands in
   for a tenant-local membership row that already exists).
2. Leg 1: `GetRecord(Sub: "solo@example.com")` with no channel
   presented (gateway/Signal send `tenant_id` empty).
3. Leg 2: `ExchangeAssertion` with a fresh Signal assertion for the
   same email, no channel presented, `DefaultAppSlug: "acme"`.

**Expected:** leg 1 serves the ceremony's verifier; leg 2 mints a JWT
with `roles[] = ["c.independent"]` and `tenant_id` = the `ind_` scope
id, so the profile GET authorizes.

**Actual:** leg 1 dummy-misses (default-tenant miss falls through to
the B1 arm); leg 2 denies with generic `Unauthenticated` — or, for a
human also enrolled as a consumer in the default tenant, mints
`roles[] = ["c.consumer"]`, which `authorize()` denies with
`PermissionDenied "provider role required"` (HTTP 403).

**Reproduces on:** commit `34122fe9` (TKT-334 diagnosis), hermetic in
`apps/core/internal/server` via the `channelWireFixture` harness
(`enrollment_wiring_channel_test.go:59`).

**The fix** — on a derived-channel miss only, retry the leg through
`authz.IndependentChannel(anchorID)` (new, `enrollment.go`, beside
`scopeForAnchor`): `enrollment_wiring.go` GetRecord email arm tries
`ResolveRecordEmailInChannel` with the `ind_` channel before the B1
fall-through; `auth_grpc.go` ExchangeAssertion, when
`res.derived` and `MintForAssertion` returns `ErrNoTenancy`, retries
once with the `ind_` channel in context. Presented channels never
reach either fallback (ADR-025:111). No new role: `c.independent` per
`matrix.go:44`.

## Implementation details

- New exported `IndependentChannel(anchorID uuid.UUID) TenantChannel`
  in `apps/core/internal/authz/enrollment.go`, directly after
  `scopeForAnchor`: `sc := scopeForAnchor(anchorID); return
  TenantChannel{Slug: sc.SchemaName, TenantID: sc.ScopeID, Schema:
  sc.SchemaName}` — the same channel shape Enroll builds at
  `enrollment.go:1260`. Pure function, no I/O, no new role.
- New server helper `independentChannelForEmail` in
  `tenant_channel_wire.go`: blind-index tag → anchor id via
  `BlindIndexUserResolver` (the same two steps
  `TenantIdentityForEmailInChannel` runs, `tenant_identity_email.go:100-119`),
  returns `authz.IndependentChannel(anchorID)`. Any miss/failure
  returns `ok=false` — callers keep today's behavior (B1 fall-through /
  generic denial), so an unenrolled email is indistinguishable from
  before.
- Call sites (derived-channel only): GetRecord email arm
  (`enrollment_wiring.go:766-799`) — after the default-channel
  `ResolveRecordEmailInChannel` misses, try the `ind_` channel and
  serve on found with the same audit shape; ExchangeAssertion
  (`auth_grpc.go:202-213`) — when `res.derived` is true and the first
  `MintForAssertion` fails, retry once with the `ind_` channel ctx.
  The presented-channel short-circuit (`res.derived == false`) is
  untouched.
- No proto, schema, migration, gateway, or web change. No
  `authorize()` change. `c.independent` already exists
  (`matrix.go:44`, `IsProviderSide` at `matrix.go:76-78`).
- Role authority (user ruling 2026-11-09): neither fallback reads
  `x-enroll-audience` or any client-presented hint. The minted
  `roles[]` come from `tenantActiveRoles` over the `ind_` scope's
  tenant-local memberships (`tenant_identity_bun.go:1156`), and a
  scope with no active grant mints nothing (fail-closed,
  `deriveTenancyFor`, `mint.go:757-764`). The enrollment ceremony's
  audience branch is the pre-existing enrollment contract and is
  untouched; the generic consumer register contract is untouched.
- Header removal (user ruling 2026-11-09, second): `x-enroll-audience`
  is deleted end to end — web `RequestOptions.enrollAudience` +
  `authEnrollStart/Finish` params + wizard call sites
  (`apps/web/src/lib/auth/api.ts`, `provider-join-wizard-component.tsx`);
  gateway CORS allowlist (`main.ts`), auth controller/service/backends,
  provider-journey controller (10 routes)/service/backends/profile
  controller; Core `enrollMetaAudience` + audience parsing in
  `resolveEnrollmentRequest`. Branch derivation is server-side:
  presented invite token → `AudienceOrgProvider` (role binds from the
  invite row inside `AcceptTenantInvitation`); no token →
  `AudienceConsumer`. `TestEnrollmentWiringAudienceHeaderIgnored` pins
  that a stale header cannot reroute an enrollment; the TKT-333 CORS
  spec now pins the header's ABSENCE; the provider-journey metadata
  spec pins it is never forwarded.

## Plan

1. Add `IndependentChannel` + server helper + both fallback call sites.
2. Covering test `TestIndependentEmailLogsInEndToEnd` (new file
   `apps/core/internal/server/independent_login_test.go`, on the
   `channelWireFixture` harness): independent enroll → leg 1 serves
   verifier → leg 2 mints `roles[] = ["c.independent"]`; unenrolled
   email still misses both legs; presented channel still wins.
3. Re-run the TKT-334 carrier suite (GET legs) plus authz + server
   suites.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped
   suite with coverage (`go test ./... -coverprofile=coverage.out`,
   `go tool cover -func=coverage.out`), run static analysis
   (`go vet ./...`), and **have the team lead perform the code review** —
   seven criteria, `A` floor, grade + per-criterion findings recorded in
   `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits
   landed, QA green cited from `## Audit`; record the close verdict +
   commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log

| Date | Decision | Reasoning |
| ---- | -------- | --------- |
| 2026-11-09 | Fallback lives in the server derived-channel sites, not in `TenantIdentityForEmailInChannel` | The authz resolver cannot tell a presented channel from a derived one; a fallback there would turn a presented-channel miss into a cross-scope probe (ADR-025:35/111 oracle). The server already carries `derived` (`tenant_channel_wire.go:110-114`), so the fallback can be restricted to the channel-less regime exactly. |
| 2026-11-09 | Anchor resolution reuses the blind index, never `LookupUserIDByEmail` | The PII read switch forbids plaintext-email reads (`pii.go:46-51`); the fallback must resolve through the same HMAC tag path the legs already use, or it reintroduces the plaintext read the switch exists to remove. |
| 2026-11-09 | New ticket TKT-335 rather than extending TKT-334 | TKT-334's Scope explicitly excludes JWT role derivation and hands the fix to the onboarding lane; extending it would rewrite its close bar. TKT-334 stays the diagnosis; this ticket is the fix, verified against TKT-334's covering test. |
| 2026-11-09 | User ruling folded in: role is derived server-side from the tenant-local membership row, never trusted from the `x-enroll-audience` header (user design ruling, 2026-11-09) | The audience header is a client-presented hint; after release the tenant-local membership row already exists, so Core can determine the principal role from membership (`tenantActiveRoles`, `tenant_identity_bun.go:1156`) and fail closed when no active grant is present. This ticket's login legs do exactly that: the fallback addresses the deterministic `ind_` channel and the minted roles are read back from that scope's memberships — the header is consulted nowhere on the derivation path. The enrollment ceremony's audience branch (`enrollment.go:1207-1262`) is the existing enrollment contract and is untouched; the generic consumer register contract is untouched. |
| 2026-11-09 | User ruling folded in: `x-enroll-audience` removed entirely, not just derived around (user ruling, 2026-11-09) | Deriving around a still-wired header leaves a trusted-hint surface in the provider path: every future reader must re-prove the header is ignored. Deleting the web send, gateway allowlist/forwarding, and Core consumption makes "no headed audience remains" mechanically checkable (AC7 grep bar). Branch selection moves server-side: invite token → org path (role from the invite row, the existing authority), no token → consumer register (untouched). The `AudienceIndependent` unit branch remains for direct `Enroll` callers; the TKT-335 covering test enrolls through it. TKT-333's CORS spec is amended to pin the header's absence (its original pin is superseded by this ruling). |

## Acceptance criteria

- [x] AC1 `go test ./internal/server/ -run TestIndependentEmailLogsInEndToEnd -v -count=1` (apps/core) → exit 0, leg 1 serves the verifier and leg 2 mints `roles[] = ["c.independent"]`
- [x] AC2 `go test ./internal/providerjourney/ -run TestProfileCarrier_GetWizardRoleLegs -v -count=1` (apps/core) → exit 0
- [x] AC3 `go test ./internal/authz/ ./internal/server/ -count=1` (apps/core) → exit 0 except the verified pre-existing failures (`TestSharedMembershipCensusIsClosedWorldAndNonVacuous` needs the scratch-DB role; 5 server tests fail identically on HEAD — see Verification)
- [x] AC4 `go vet ./internal/authz/ ./internal/server/` (apps/core) → exit 0
- [x] AC5 `node scripts/gate-doc-integrity.mjs --quiet` → REGRESSION=0
- [x] AC6 This ticket records the exact repro (enroll audience, leg 1/leg 2 inputs, expected vs actual) and the fix with `file:line`
- [x] AC7 `grep -rn "x-enroll-audience\|enrollAudience" apps/web/src apps/gateway/src apps/core/internal apps/core/cmd` → only historical comments and the two negative pins (ignored-header tests) remain; no send, forward, or consumption
- [x] AC8 `npx tsc --noEmit` (apps/gateway, apps/web) → exit 0; `npx jest src/main-cors.spec.ts src/provider-journey/provider-journey.service.spec.ts` (apps/gateway) → PASS; `npx jest src/app/provider/join/page.wizard.spec.tsx` (apps/web) → PASS

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | backend-dev | Ticket cut; implementation in progress | pending testing/QA/closer |
| 2026-11-09 | backend-lead | QA-stage code review (full review mandatory: authz + >5 prod lines) + AC1–AC8 re-verified; commits `f12005320`/`37265b032` | grade A — A: follows repo patterns (BlindIndexProvider-style optional capability, delegating wrapper, in-code file:line citations); B: narrow — two gated fallback hops + user-ruled header deletion, no authorize() change, presented channels untouched, no drive-by refactors beyond the ruled header removal; C: fail-closed everywhere (unwired capability → ok=false → today's behaviour; miss → original mint/denial stands; blind-index read, no plaintext email; no client hint consumed; replace-not-union keeps sub/roles/provider-row one identity); D: two modes — in-memory suite green + Bun prod read via tenantActiveRoles, live-verified on dev stack (c.independent JWT, profile renders); E: covering + negative tests (unenrolled misses both legs, consumer-only mint unchanged, stale header ignored, TKT-334 GET legs green); F: goal met, scope honored; TKT-333's spec amended (supersession recorded in Decision log) — TKT-333's own ticket body still names the removed header, flagged as follow-up for its owner, not edited by this slice; G: go build/vet exit 0, staticcheck SA1019 single hit pre-existing in untouched `provider_embeddings_writer.go:187`. Preconditions: slices committed under `Refs: TKT-335` (f12005320, 37265b032), toolchain re-run green (authz suite: only the venue-dependent census failure, `role "csprng_rls_test" does not exist`, re-confirmed live). Close verdict: ACCEPT, 100% ACs ticked. |

## Verification

- `go test ./internal/server/ -run TestIndependentEmailLogsInEndToEnd -v -count=1` → PASS (leg 1 serves verifier, leg 2 mints `["c.independent"]`, unenrolled email misses both legs)
- `go test ./internal/server/ -run 'TestEnrollmentWiringAudienceHeaderIgnored|TestEnrollmentWiringResolutionDefaults|TestEnrolledCsideEmailLogsInEndToEnd' -v -count=1` → PASS (stale header ignored, token → org, consumer register untouched)
- `go test ./internal/providerjourney/ -run TestProfileCarrier_GetWizardRoleLegs -count=1` → ok (TKT-334 GET legs)
- `go vet ./internal/authz/ ./internal/server/` → exit 0; `gofmt -l` on touched Go files → clean
- `go test ./internal/authz/ -skip TestSharedMembershipCensusIsClosedWorldAndNonVacuous -count=1` → ok. The skipped test needs scratch-DB role `csprng_rls_test`; verified failing identically on HEAD (`git show HEAD:...enrollment.go` swap) — pre-existing infra, not this slice.
- `go test ./internal/server/ -count=1` → exactly 5 failures, all verified failing on HEAD with my files swapped out: `TestStoreWrappedKeysJWTLiveVenueStores`, `TestStoreWrappedKeysLiveVenue` (foreign lane's `auth_grpc_store_test.go` hunks), `TestComposedSearchDenialWritesOneDenyPathAuditRecord`, `TestComposedSearchWritesAuditRow` (missing `CSPRNG_RLS_TEST_DATABASE_URL`), `TestEnrollmentWiringTenantOrphanStaysUnservable`. No new failures.
- Gateway: `npx tsc --noEmit` exit 0; `npx eslint` on 10 touched files exit 0; jest `main-cors + provider-journey.service + provider-profile.controller` PASS; `auth.controller.spec` 4 failed — identical count to TKT-333's pre-existing record.
- Web: `npx tsc --noEmit` exit 0; eslint on 3 touched files exit 0; jest wizard spec 9/9 PASS.
- `grep -rn "x-enroll-audience\|enrollAudience" apps/web/src apps/gateway/src apps/core/internal apps/core/cmd` → only historical comments + the two negative pins remain.

## Files touched (TKT-335)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-335-independent-login-derivation.md` | This ticket | f1200532 |
| `docs/tickets/README.md` | Index row | f1200532 |
| `apps/core/internal/authz/enrollment.go` | Exported `IndependentChannel` constructor | f1200532 |
| `apps/core/internal/server/tenant_channel_wire.go` | `independentChannelForEmail` + `blindIndexerOfRepo` helpers | f1200532 |
| `apps/core/internal/server/enrollment_wiring.go` | GetRecord email-arm `ind_` fallback (derived channel only); remove `enrollMetaAudience` + audience parsing (token → org, else consumer) | f1200532 |
| `apps/core/internal/server/enrollment_wiring_test.go` | `TestEnrollmentWiringAudienceHeaderIgnored` replaces independent-branch pin; resolution-defaults updated | f1200532 |
| `apps/core/internal/server/auth_grpc.go` | ExchangeAssertion `ind_` retry (derived channel only) | f1200532 |
| `apps/core/internal/server/independent_login_test.go` | `TestIndependentEmailLogsInEndToEnd` covering test | f1200532 |
| `apps/gateway/src/main.ts` | CORS allowlist without `x-enroll-audience` | f1200532 |
| `apps/gateway/src/main-cors.spec.ts` | Pins header ABSENCE (TKT-333 spec amended) | f1200532 |
| `apps/gateway/src/auth/auth.controller.ts` | Drop `x-enroll-audience` header read | f1200532 |
| `apps/gateway/src/auth/auth.service.ts` | Drop `enrollAudience` from forward context | f1200532 |
| `apps/gateway/src/auth/backends.ts` | Drop `enrollAudience` field + metadata forward | f1200532 |
| `apps/gateway/src/provider-journey/provider-journey.controller.ts` | Drop header param on all 10 routes | f1200532 |
| `apps/gateway/src/provider-journey/provider-journey.service.ts` | Drop `enrollAudience` from call context | f1200532 |
| `apps/gateway/src/provider-journey/backends.ts` | Drop metadata forward | f1200532 |
| `apps/gateway/src/provider-journey/provider-profile.controller.ts` | Drop `enrollAudience` field | f1200532 |
| `apps/gateway/src/provider-journey/provider-journey.service.spec.ts` | Pins header never forwarded | f1200532 |
| `apps/web/src/lib/auth/api.ts` | Drop `enrollAudience` option + enroll params | f1200532 |
| `apps/web/src/app/provider/join/provider-join-wizard-component.tsx` | Wizard sends no audience | f1200532 |
| `apps/web/src/app/provider/join/page.wizard.spec.tsx` | Call assertions without audience arg | f1200532 |
| `docs/sessions/2026-11-09.md` | Session section appended | f1200532 |

## Live re-diagnosis (2026-11-09, post-TKT-335 `f1200532`)

**Live trace — channel presented per leg, JWT roles before/after.** Full
wizard path executed against the running dev stack (web :3000,
gateway :3001, core :50051, signal :61666), fresh email
`livediag403+<ts>@example.com`, empty-requirement intake (auto-release
path):

- Intake (anonymous `SubmitEvidence`, empty set) → auto-release wrote,
  in `tenant_ggwp.memberships`: `c.independent` for user
  `0937cd63-…` at 15:09:00 (the (tenant, email_lookup)-derived user
  id) + active provider row.
- Enroll (wizard password stage) → `c.consumer` for user
  `7677571b-…` at 15:09:25 (the anchor-derived user id,
  `DeriveTenantUserID(anchor, ggwp)`), ident row committed.
- Leg 1 `GetRecord` (Signal → Core): `tenant_id` EMPTY (Signal
  `records.rs` hardcodes `String::new()`), so channel-less →
  derived ggwp (default slug) → consumer verifier served. Login
  succeeded. `res.derived` was TRUE; no channel was presented.
- Leg 2 `ExchangeAssertion` (gateway `loginFinish`, no `tenantId`
  forwarded): `tenant_id` EMPTY → derived ggwp → mint SUCCEEDED
  consumer-only. The TKT-335 `ind_` retry is gated on
  `ErrNoTenancy`; with `err == nil` it never fired. JWT (read from
  the live page's `csprng_auth_token` cookie): `sub=7677571b-…`,
  `roles=["c.consumer"]`, `tenant_id=bdafd5a7-…` (ggwp).
- Profile GET → HTTP 403 `provider role required`
  (`authorize()`, providerjourney `service.go:177`): consumer JWT
  + provider row keyed on the OTHER user id.

**Root cause.** TKT-335's hermetic population (independent enroll in
the `ind_` scope, nothing else) does not match the live wizard
population: the provider grant lives in the SAME derived default-slug
schema under the ADR-040 auto-release derivation — a second
tenant-local user id (`DeriveAutoReleaseUserID(tenant, email_lookup)`,
`providerjourney/auto_release.go:115`), with NO ident row, so the
anchor-derivation identity read cannot see it
(`LookupIdentityByUserID` requires the ident row). The dropped hop is
the mint leg's post-mint step, not a presented channel, not
`res.derived`, not the blind index (it resolved fine), not the
bootstrap credential (separate, never the bearer).

**The fix** (derived-channel only; no header reintroduced, no
`authorize()` change, presented channels untouched):

- `authz.DeriveAutoReleaseUserID` (new
  `authz/tenant_provider_identity.go`) — the derivation, single-sourced;
  `providerjourney.DeriveAutoReleaseUserID` now delegates to it.
- `authz.TenantProviderIdentityForEmailInChannel` (same file):
  email → blind tag → auto-release user id → ACTIVE memberships
  roles in the same channel (new optional
  `TenantRolesByUserIDStore` capability: Bun + InMemory stores,
  delegated on both membership repositories, fail-closed when
  unwired); returns the identity only when a provider-side role is
  present.
- `authz.MintForIdentity` (`authz/signal_envelope.go`): mint for a
  pre-resolved identity; `MintForAssertion`'s channeled branch now
  shares its tail.
- Server hop (`server/auth_grpc.go`, after the TKT-335 retry):
  when the derived-channel mint succeeded without a provider-side
  role (`claimsHaveProviderSideRole`, `server/tenant_channel_wire.go`),
  resolve the provider identity in the same channel and replace
  the mint; any miss/failure keeps the first mint unchanged.

**Hermetic evidence.** New
`TestAutoReleasedProviderMintReplacesConsumerMint`
(`server/independent_login_test.go`): consumer enroll + seeded
auto-release grant → leg 1 serves the consumer verifier → leg 2
mints `roles=["c.independent"]`, `sub=<auto-release user id>`,
tenant = the derived channel; clearing the grant mints consumer
unchanged. `TestIndependentEmailLogsInEndToEnd` and
`TestProfileCarrier_GetWizardRoleLegs` still PASS.

**Live evidence (after fix).** Core rebuilt by the running air
watcher; fresh wizard run (`livefix403+<ts>@example.com`):
profile stage renders `Provider Profile` with NO `Permission denied`;
minted JWT: `sub=dfb93262-…`, `roles=["c.independent"]`,
`tenant_id=bdafd5a7-…` (ggwp); DB confirms `tenant_ggwp.memberships`
holds `c.independent` for `dfb93262-…` at 15:17:55.

**QA gates.** `go test ./internal/authz/` ok (skipping the 2
pre-existing venue-dependent tests); `go test
./internal/providerjourney/` ok; `go test ./internal/server/`
shows exactly the 5 failures TKT-335 already recorded as
pre-existing on HEAD (2 `TestStoreWrappedKeys*LiveVenue`, 2
`TestComposedSearch*`, `TestEnrollmentWiringTenantOrphanStaysUnservable`);
`go vet` exit 0 on the three touched packages; `go tool
staticcheck -checks SA1019` shows only the 1 pre-existing finding
(`provider_embeddings_writer.go:187`, untouched file); `gofmt -l`
clean on all touched files. Onboarding/tenant-journey and TKT-125
untouched.

### Decision log (live re-diagnosis, appended)

| Date | Decision | Reasoning |
| ---- | -------- | --------- |
| 2026-11-09 | Fix at the mint hop (ExchangeAssertion post-mint step), not in `TenantIdentityForEmailInChannel` | The provider grant has no ident row, so the ident-keyed resolution cannot see it at any call site; widening that resolver would change every caller's contract (incl. the verifier read) for ONE population. The mint hop owns the tenancy decision and already carries the TKT-335 derived-channel precedent, so the replacement lives there, gated identically. |
| 2026-11-09 | Replace (not union) the mint when a provider identity resolves | `GetProviderProfile` resolves the provider row by JWT subject (`ResolveProviderBySubject`: WHERE user_id = subject); a union-roles JWT on the consumer subject authorizes and then misses the provider row. Replacing the mint makes sub, roles and provider row one identity — the same one live bookkeeping already stores. |
| 2026-11-09 | Derivation moved into authz with a delegating wrapper, not duplicated | Two implementations of the same convergence key would silently fork the user id (sha256 preimage-format drift). `providerjourney.DeriveAutoReleaseUserID` stays the name callers know, and delegates. |

### Audit (live re-diagnosis, appended)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | backend-dev | Live repro (full wizard, fresh email) + hermetic regression test + live re-verify; QA gates (authz/providerjourney suites ok; server suite = TKT-335's 5 pre-existing failures only; vet/staticcheck/gofmt per Verification above) | Fix landed; commit follows by explicit pathspec with `Refs: TKT-335`, never pushed; foreign paths untouched |
