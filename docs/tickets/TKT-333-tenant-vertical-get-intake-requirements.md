<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant-vertical GetIntakeRequirements (mirror POST tenant resolution)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, security, architecture
- **Status:** draft
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (PM, author/cutter); backend-dev (pending, implementer); backend-testing (pending, testing); devops-qa (pending, QA); backend-lead (pending, closer)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

`GET /api/v1/providers/join/evidence` returns the requirement set of the Host-derived tenant's vertical — a tutoring tenant gets an empty list with `attached: true`, a general tenant gets the non-empty business list — by resolving tenancy exactly like `POST` (gateway forwards `x-tenant-slug`, Core anonymous branch shares the [TKT-332](TKT-332-anonymous-submit-evidence-slug-resolution.md) resolution including dev default-slug precedence, tenant vertical resolves through the tenancy-bound engine, then `AssessIntake`), with an unknown slug failing closed to the generic deny and no platform-default fallback.

## Background / context

- [TKT-293i](TKT-293i-provider-join-intake-get-transport.md) landed `GetIntakeRequirements` as a platform-default read, on an explicit recorded tenancy decision: a zero `TenantID` + `policy.DefaultVertical`. That decision predates [TKT-332](TKT-332-anonymous-submit-evidence-slug-resolution.md), which made the anonymous `POST` tenant-resolvable in-process (slug → tenant id, `x-tenant-slug`, `CSPRNG_DEFAULT_TENANT_SLUG` precedence). The GET now has a tenancy source available and does not use it.
- ADR-040 D3 keys the requirement set by tenancy, and [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [ADR-038](../adr/ADR-038-vertical-policy-subject.md) make the tutoring vertical (`VerticalTutoring`, `policy/vertical.go:11`) an empty-list vertical (`ListNone`, `vertical.go:93`). A tutoring tenant therefore correctly yields an empty requirement list; the platform default (`DefaultVertical = VerticalGeneral`, `vertical.go:24`) yields the non-empty business list.
- [TKT-332](TKT-332-anonymous-submit-evidence-slug-resolution.md) (in-progress, shared resolution) owns the slug seam: gateway `x-tenant-slug` overwrite-last (`backends.ts:135`), Core anonymous branch in `jwt_tenant_interceptor.go:390` (slug read `:393-397`, `DefaultTenantSlug` precedence `:393`), `TenantSlugResolver` wired from `BunTenantStore.FindBySlug` (`server.go:1288`). This ticket consumes that seam for the GET; it does not rebuild it.
- Web consumer (unchanged by this ticket): `fetchIntakeRequirements` (`apps/web/src/lib/provider-journey/api.ts:430`) GETs `INTAKE_PATH` (`api.ts:406`) and parses `IntakeResponse` (`api.ts:414-419`); the `provider/join` page renders whatever list the GET returns, so a wrong list is shown to real tenants today.

## Scope

- In scope:
  - Gateway GET: the `getIntakeRequirements` controller (`apps/gateway/src/provider-journey/provider-join-evidence.controller.ts:95-104`) reads the Host-derived `req.tenantSlug` exactly like the POST handler (`:66-67`) and threads it into `ProviderJourneyCallContext.tenantSlug`. The existing `metadataForProviderJourney` overwrite-last `x-tenant-slug` leg (`backends.ts:135-137`) and `ProviderJourneyService.getIntakeRequirements` forward (`provider-journey.service.ts:349`) are consumed unchanged.
  - Core interceptor: `GetIntakeRequirements` joins the existing anonymous branch in `jwt_tenant_interceptor.go:390` (the `method == SubmitEvidence` condition at `:390` gains the `GetIntakeRequirements` full method name), so the GET shares the TKT-332 resolution byte-for-byte, including `DefaultTenantSlug` precedence and shape validation. It is NOT added to the JWT tenant interceptor's enforced set.
  - Core handler: `GetIntakeRequirements` (`apps/core/internal/providerjourney/intake.go:35`) reads the attached `TenantContext` exactly like `SubmitEvidence` (`evidence.go:109-115`), resolves the tenant vertical through `authz.ResolveVerticalForTenancy` with the tenancy-bound `Engine.Resolve`, then `policy.AssessIntake(true, set, nil)` as today. The zero-`TenantID` + `DefaultVertical` platform-default read (`intake.go:46`) is deleted.
  - Core wiring: a tenant-industry reader seam on `providerjourney.Deps` (`service.go:35`), wired in `server.go` pjDeps (`:1521`) from the existing `tenantDir` (`authz.NewBunTenantDirectory`, `server.go:1162`).
- Out of scope / non-goals:
  - `POST SubmitEvidence` is unchanged, including its `Engine.Resolve(policy.OverrideKey{TenantID: tenantID, Vertical: policy.DefaultVertical}, "")` at `evidence.go:141` and its empty-set refusal (`evidence.go:142-144`). The GET does not copy the POST's empty-set refusal (an empty set is the truthful tutoring answer on the read) and does not copy its `DefaultVertical` choice (see Implementation details — copying that vertical choice would re-introduce this bug).
  - No proto change: `GetIntakeRequirementsRequest`/`GetIntakeRequirementsResponse` (`provider.proto:261-276`) are unchanged; the request carries no tenancy field and stays that way (tenancy arrives via metadata/interceptor, never a caller field).
  - No web change: `fetchIntakeRequirements`, `IntakeResponse`, and the `provider/join` page are consumed as fixed.
  - No ADR-040 amendment text in this ticket (deviation recorded here; amendment is a follow-up risk).
  - No per-tenant override hydration beyond the landed `Engine.Resolve` semantics: `Resolve`'s bool is the override-hit signal and the set is consumed either way, same as `SubmitEvidence` (`evidence.go:131-141`).

<!-- SCOPE BOUNDARY RULE (user directive 2026-10-15, binding on new tickets):
  For every interface this ticket CONSUMES, the Scope must state where
  the boundary sits: which half is this ticket's work and which half
  belongs to the ticket that owns the interface. Naming a dependency is
  not enough — "driven against the TKT-207b primitives" without saying
  WHICH primitives this ticket drives leaves the driver unowned (that is
  how the media plane went unbuilt under 16 green ACs, TKT-207c).
  Enforced structurally by `scripts/gate-ticket-scope-clarity.mjs`
  (fail-closed in `.husky/pre-commit`): F2/F3 require both lists to be
  present. The TRUTH of the stated boundaries is graded by QA/review,
  never by the gate. -->

| Consumed interface | This ticket's half | Owning ticket's half |
|---|---|---|
| `x-tenant-slug` metadata seam (gateway `backends.ts:135`, Core `jwt_tenant_interceptor.go:390`) | Add the GET controller's `tenantSlug` threading and add `GetIntakeRequirements` to the anonymous-branch condition; reuse the seam unchanged | [TKT-332](TKT-332-anonymous-submit-evidence-slug-resolution.md) owns the seam itself (slug source, overwrite-last, `TenantSlugResolver`, `DefaultTenantSlug` precedence, fail-closed attach) |
| `authz.ResolveVerticalForTenancy` (`vertical_resolution.go:60`) + `BunTenantDirectory.IndustryForTenant` (`enrollment_bun.go:432`) | Call it from the GET handler with the attached tenant id, the service `Engine`, and the new `Deps` industry-reader; map its errors as pinned below | [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) owns the resolution function, the `industryReader` method set, and the unmappable-floors-to-general rule |
| `policy.Engine.Resolve` (`precedence.go:198`) + `policy.AssessIntake` (`intake.go:89`) | Consume the resolved set via `AssessIntake(true, set, nil)` and map `IntakeResult{Vertical, Requirements, Missing, Attached}` onto the existing proto fields | [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) owns the engine precedence and the `AssessIntake` attached-branch semantics |
| `fetchIntakeRequirements` / `IntakeResponse` (`api.ts:414-431`) | Consume unchanged; the corrected list flows through the same client | [TKT-103f](TKT-103f-requirement-driven-intake-form.md) owns the client contract and page |

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. With gateway + Core running, resolve a tutoring tenant slug (a tenant whose `public.tenants.industry` is `tutoring`, e.g. a seeded slug).
2. `curl -s -H 'Host: <tutoring-slug>.brand.example' http://gateway/api/v1/providers/join/evidence` (no `Authorization` header — the anonymous path).
3. Read the response `requirements` list.

**Expected:** an empty `requirements` list with `vertical: "tutoring"` and `attached: true` (the tutoring catalogue entry is `ListNone`, `vertical.go:93`; `AssessIntake(true, emptySet, nil)` yields `Missing: []`, `Attached: true`).

**Actual:** the non-empty general/business list (`business_registration`, `registering_authority`, `registered_practitioner_name`) with `vertical: "general"`, because `intake.go:46` resolves `policy.OverrideKey{TenantID: uuid.Nil, Vertical: policy.DefaultVertical}` — the platform default, never the caller's tenancy.

**Reproduces on:** HEAD at cut time (2026-11-09), dev stack.

**Root cause (verified at cut time)**

- `apps/core/internal/providerjourney/intake.go:46` always resolves the zero-`TenantID` + `DefaultVertical` set, so the caller's tenancy (and its vertical) never enters the read.
- The gateway GET controller (`provider-join-evidence.controller.ts:97-103`) never threads `tenantSlug`, so no `x-tenant-slug` metadata is set on the GET call (contrast the POST at `:66-73`).
- The Core anonymous branch (`jwt_tenant_interceptor.go:390`) matches only `SubmitEvidence`, so even a slug-bearing GET would attach no tenancy.
- Contrast the POST path (`evidence.go:140-141`), which resolves with the attached `TenantID`. Note `evidence.go:141` still passes `Vertical: policy.DefaultVertical` — the tenancy-bound `TenantID` is what makes the POST tenant-scoped; the vertical choice is the platform default there too (out of scope here, see Scope). The GET must therefore copy the POST's tenancy construction (attached `TenantContext` → tenant id → tenancy-bound `Engine.Resolve`) but resolve the vertical from the tenant row, not from the default — copying `DefaultVertical` would keep the tutoring bug.

**The fix** — gateway forwards the slug on GET; Core anonymous branch shares the TKT-332 resolution; handler resolves the tenant vertical via the tenancy-bound engine and `AssessIntake`:

- `apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` (`getIntakeRequirements`, `:97`) — read `req.tenantSlug` exactly like `submitEvidence` (`:66-67`) and add `tenantSlug` to the `ProviderJourneyCallContext`. No 403 for an unresolved slug (Core decides, same as POST).
- `apps/core/internal/server/jwt_tenant_interceptor.go` (`:390`) — extend the anonymous-branch condition from `method == SubmitEvidence` to also match `GetIntakeRequirements`; the slug read, shape validation, `DefaultTenantSlug` precedence, and `TenantSlugResolver` attach are shared unchanged. Not added to the enforced set.
- `apps/core/internal/providerjourney/intake.go` (`:35-46`) — delete the zero-`TenantID` read; read `authz.TenantContextFrom(ctx)` like `evidence.go:109-115`; resolve via `authz.ResolveVerticalForTenancy(tenantID, s.deps.Engine, s.deps.<industry reader>)`; return `policy.AssessIntake(true, set, nil)` mapped onto the existing proto fields. Empty resolved set is returned verbatim (truthful tutoring answer), never refused.
- `apps/core/internal/providerjourney/service.go` (`Deps`, `:35`) — add the industry-reader seam (see Implementation details).
- `apps/core/internal/server/server.go` (pjDeps, `:1521`) — wire the new seam from the existing `tenantDir`.

## Implementation details

- **Tenancy source (committed): the TKT-332 anonymous resolution, shared, not duplicated.** Gateway sets `x-tenant-slug` last from the Host-derived `tenantSlug` only (`backends.ts:135-137`, landed — this ticket adds only the GET controller's threading). Core resolves slug → tenant id in the anonymous branch (`jwt_tenant_interceptor.go:390-397`), including `DefaultTenantSlug` precedence (`:393-394`: when `CSPRNG_DEFAULT_TENANT_SLUG` is set it is the provided context and the Host slug is ignored). The GET handler reads the attached context with the `evidence.go:109-115` shape: `tc, ok := authz.TenantContextFrom(ctx)`; `!ok || tc == nil || tc.TenantID == ""` → `NOT_FOUND "not found"`; `uuid.Parse` failure → same `NOT_FOUND "not found"` (byte-identical generic deny, D6 no-oracle). No JWT path, no bearer, no service identity on this RPC.
- **Vertical resolution seam (committed): `authz.ResolveVerticalForTenancy` (`vertical_resolution.go:60`), not a new query and not `DefaultVertical`.** The tenant row's vertical column is `public.tenants.industry` (`models.Tenant.Industry`, `public.go:67`); Core reads it today only through the `industryReader` interface (`IndustryForTenant(tenantID uuid.UUID) (string, error)`, `vertical_resolution.go:36`) implemented by `BunTenantDirectory.IndustryForTenant` (`enrollment_bun.go:432`, behind the `active` gate, unknown/inactive collapse to the generic refusal). The handler calls `authz.ResolveVerticalForTenancy(tenantID, s.deps.Engine, reader)`, which canonicalises with `policy.ParseVertical`, floors a non-empty unmappable value to `VerticalGeneral` (D6a read-path floor), refuses an empty/unresolvable tenancy, and resolves the set through `engine.Resolve(policy.OverrideKey{TenantID: tenantID, Vertical: v}, "")` (`vertical_resolution.go:83`). `ResolveVerticalForTenancy` is the established tenant-vertical seam; inventing a second `tenants.industry` read in `intake.go` is forbidden.
- **New `Deps` seam (committed):** `providerjourney.Deps` gains one field, e.g. `TenantIndustry TenantIndustryReader`, where `TenantIndustryReader` is a local interface in `service.go` with exactly the pinned method set `IndustryForTenant(tenantID uuid.UUID) (string, error)` (the `authz` interface is unexported, so the local interface is the named seam; `*authz.BunTenantDirectory` satisfies it structurally). Wiring: `server.go` pjDeps sets it from the existing `tenantDir` (`server.go:1162`) when non-nil. Nil reader or nil `Engine` → `UNAVAILABLE "intake unavailable"` (the existing GET message, kept). Tests inject a fake reader recording the tenant id it was handed.
- **What is copied from `evidence.go:132-144` and what is not (committed):** copied — the attached-`TenantContext` tenancy read (`:109-115`), the tenancy-bound `Engine.Resolve` consumption (`:141`, bool is the override-hit signal, set consumed either way), and `AssessIntake` as the response constructor. Not copied — `Vertical: policy.DefaultVertical` (`:141`): the POST's vertical is the platform default and copying it would keep the defect; the GET's vertical comes from `ResolveVerticalForTenancy`. Not copied — the empty-set refusal (`:142-144`): on the read, an empty set is the truthful tutoring answer and is returned verbatim.
- **Error mapping (committed):** absent/unresolvable tenancy and `ErrVerticalUnresolvable` (empty industry, row missing, lookup error) → `NOT_FOUND "not found"`, byte-identical to the no-tenancy miss (no tenant-existence or vertical oracle). Nil `Engine` or nil industry reader → `UNAVAILABLE "intake unavailable"`. Success → the `AssessIntake(true, set, nil)` mapping already in `intake.go:55-69` (`Vertical`, `Requirements{Key,Label,Expires}`, `Missing`, `Attached: true`), unchanged in shape. No caller-supplied tenancy is accepted on any surface (no request field, no metadata key beyond the gateway-set `x-tenant-slug`); the handler does not read `x-tenant-slug` itself (the interceptor owns it).
- **Platform-default read retirement (committed, pinned — tenancy-only):** the zero-`TenantID` + `DefaultVertical` read is retired in this ticket; there is no platform-default fallback for an unknown, absent, or unresolvable slug. Rationale: a fallback would serve the general list to unknown slugs, which is both an oracle-adjacent wrong answer (the POST denies the same caller generically) and the exact wrong-list defect this ticket removes; parity with the POST's fail-closed posture is the only posture that cannot leak one tenancy's list to another. The pre-TKT-332 rationale (no tenancy source existed) no longer holds now that the TKT-332 seam exists. Deferring the retirement would leave two read postures to maintain and an AC-shaped hole (unknown slug → general list) that no later ticket is named to close.
- **Boundary:** gateway owns the slug source (Host parse) and the GET threading; Core owns slug→id resolution (via the shared TKT-332 branch), vertical resolution (via `ResolveVerticalForTenancy`), and the fail-closed responses; the proto, the web client, and every other RPC are untouched. One tenancy rule, stated once: the slug is the sole tenancy source for this RPC, resolved by the shared anonymous branch.
- **Bugfix scope discipline:** only the defective path changes — gateway GET controller (one handler), interceptor anonymous-branch condition (one condition), `intake.go` handler, one `Deps` field, one wiring line. No drive-by refactors, no reformatting of untouched lines. This fix touches tenant-isolation-adjacent resolution, so it takes the full QA-stage code review regardless of line count.

## Plan

1. Gateway: thread `tenantSlug` on the GET controller (`provider-join-evidence.controller.ts:97`), reusing `ProviderJourneyCallContext.tenantSlug` and the landed overwrite-last metadata leg; add/extend the gateway spec for the GET slug forward (caller-supplied `x-tenant-slug` never survives).
2. Core interceptor + wiring: add `GetIntakeRequirements` to the anonymous-branch condition (`jwt_tenant_interceptor.go:390`); add the `Deps` industry-reader seam (`service.go`) and wire it from `tenantDir` in `server.go` pjDeps.
3. Core handler: rewrite `GetIntakeRequirements` per the pinned construction (tenancy read → `ResolveVerticalForTenancy` → `AssessIntake(true, set, nil)` → proto mapping); rewrite/extend `intake_test.go` (tutoring → empty + `attached: true`; general → non-empty; unknown/absent tenancy → generic deny; default-slug precedence parity with POST; nil `Engine`/reader → `UNAVAILABLE`).
4. Retire the platform-default read: delete the zero-`TenantID` Resolve (`intake.go:46`) and its now-false doc comments; verify no other caller depends on the default read (`grep -rn "GetIntakeRequirements" apps/` shows only the GET path).
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`, scoped to the touched packages), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
|---|---|---|---|
| 2026-11-09 | Cut as TKT-333 (next free number) | `ls docs/tickets` at cut: highest numeric file is TKT-332; `ls docs/tickets/TKT-333*` → no such file; no TKT-333 row in README | Lettered child of 331 (rejected: this is a bugfix on the landed 293i/332 seam with its own close bar, not a scoped phase of the intake parent) |
| 2026-11-09 | Priority P1 (PM may re-level with a dated row) | README band P1 = live-path correctness defect: a committed product path returns a wrong answer to a real caller, with no security, data-integrity, or money consequence. The GET returns the general list to a tutoring tenant — a wrong requirement list shown on the live provider-join page. P0 requires an active unmitigated breach (absent); P2 is data-integrity risk in landed code (nothing is lost or corrupted — the read is wrong, the POST still validates) | P2 (rejected: the defect is a wrong answer on a read, not a data-integrity risk — no write is lost or double-applied); P0 (rejected: no exposure, no cross-tenant write) |
| 2026-11-09 | Tenancy-only GET; platform-default read retired in this ticket (pinned, not deferred) | A fallback would serve the general list to unknown slugs while the POST generically denies the same caller — a wrong answer and a posture split. The pre-332 reason for the default read (no tenancy source) no longer exists. Parity with the POST's fail-closed posture is the only posture that cannot leak one tenancy's list to another | Deferring retirement to a follow-up (rejected: leaves the defect's unknown-slug half live with no named closer); keeping the default as a miss-only fallback (rejected: same wrong-answer class as the bug) |
| 2026-11-09 | Tenant vertical via `authz.ResolveVerticalForTenancy`, not by copying `evidence.go:141`'s `DefaultVertical` | Verified at cut: `evidence.go:141` resolves `Vertical: policy.DefaultVertical` — copying that vertical choice keeps the tutoring bug (general list for every tenant). The tenant row's vertical is `public.tenants.industry`, read today only through `industryReader`/`BunTenantDirectory.IndustryForTenant`; `ResolveVerticalForTenancy` is the pinned seam that canonicalises, floors unmappable to general, and resolves tenancy-bound. The POST's tenancy construction (attached context → tenant id → `Engine.Resolve`) is copied; its vertical choice is not | Copying `evidence.go:141` verbatim including `DefaultVertical` (rejected: re-introduces the defect); a new direct `tenants.industry` query in `intake.go` (rejected: a second read of the same column, drifting from the pinned seam) |
| 2026-11-09 | GET added to the shared TKT-332 anonymous branch, not a new branch or resolver | The TKT-332 branch already implements slug shape validation, `DefaultTenantSlug` precedence, fail-closed attach, and generic deny. A second branch would fork the precedence rule and the deny posture. Adding the method name to the branch condition is the smallest change that shares the rule | A GET-specific slug resolver (rejected: forked precedence/deny rules); JWT enforced set (rejected: denies every anonymous call — the exact 401 the page hit under 293i) |
| 2026-11-09 | `ErrVerticalUnresolvable` maps to generic `NOT_FOUND "not found"`; empty set returned verbatim | An unresolvable vertical must not become an empty list (that is the automatic-release trigger per `vertical_resolution.go:16-19`) and must not become an oracle (distinguishing unknown tenant from known tenant is a tenancy-existence leak). The tutoring empty set, by contrast, is a successful resolution of a known tenancy and is the truthful answer | Mapping unresolvable to `UNAVAILABLE` (rejected: distinguishes store-down from unknown-tenant only by accident and breaks POST parity); refusing the empty tutoring set like the POST (rejected: the read must show the truthful empty list, `attached: true`) |
| 2026-11-09 | Local `TenantIndustryReader` interface on `Deps` with the pinned single method | `authz.industryReader` is unexported, so `providerjourney` cannot name it; a local interface with the identical method set is the seam, satisfied structurally by `*authz.BunTenantDirectory` (wired from the existing `tenantDir`). Fake readers in tests record the tenant id handed to them | Exporting the `authz` interface (rejected: widens another package's API for one consumer); asserting to a concrete `*BunTenantDirectory` in `Deps` (rejected: untestable without a DB) |

## Acceptance criteria

- [ ] AC1 — Tutoring tenant yields the empty list with `attached: true`: `cd apps/core && go test ./internal/providerjourney/ -run '^TestCoreGetIntakeRequirementsTutoringEmpty$' -count=1 -v` exits 0 and output contains exactly 1 `--- PASS: TestCoreGetIntakeRequirementsTutoringEmpty` line (`grep -c "^--- PASS: TestCoreGetIntakeRequirementsTutoringEmpty"` = 1). The named test attaches a `TenantContext` for a tenant whose fake industry reader returns `tutoring` and asserts `len(Requirements) == 0`, `Vertical == "tutoring"`, `Attached == true`, `Missing` empty.
- [ ] AC2 — General tenant yields the non-empty list: `cd apps/core && go test ./internal/providerjourney/ -run '^TestCoreGetIntakeRequirementsGeneralNonEmpty$' -count=1 -v` exits 0 and output contains exactly 1 `--- PASS: TestCoreGetIntakeRequirementsGeneralNonEmpty` line. The named test (fake industry reader returns `general`) asserts `len(Requirements) == 3` (business list), `Vertical == "general"`, `Attached == true`, `Missing` is the full required key list.
- [ ] AC3 — Unknown/absent tenancy fails closed to the generic deny: `cd apps/core && go test ./internal/providerjourney/ -run '^TestCoreGetIntakeRequirementsUnknownTenantGenericDeny$' -count=1 -v` exits 0 and output contains exactly 1 `--- PASS: TestCoreGetIntakeRequirementsUnknownTenantGenericDeny` line. The named test asserts both the absent-context case and the unresolvable-industry case return `codes.NotFound` with message `not found` (byte-identical), never an empty list.
- [ ] AC4 — Default-slug precedence parity with POST: `cd apps/core && go test ./internal/server/ -run '^TestAnonymousGetIntakeDefaultSlugTakesPrecedence$' -count=1 -v` exits 0 and output contains exactly 1 `--- PASS: TestAnonymousGetIntakeDefaultSlugTakesPrecedence` line. The named test mirrors TKT-332's `TestAnonymousDefaultSlugTakesPrecedenceOverHostSlug` for the GET: `DefaultTenantSlug` set + bogus Host slug → the GET reaches the handler under the default tenant's context.
- [ ] AC5 — Gateway forwards the Host slug on GET: `cd apps/gateway && npx jest src/provider-journey --runInBand` exits 0, and the suite contains a named case asserting the GET controller threads `tenantSlug` into the call context (caller-supplied `x-tenant-slug` never survives). Box bar: jest exit 0 AND `grep -c "tenantSlug" apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` ≥ 4 (POST read + GET read + both ctx fields).
- [ ] AC6 — The platform-default read is retired: `grep -rn "uuid.Nil" apps/core/internal/providerjourney/intake.go` returns no hits (exit 1), and `grep -c "DefaultVertical" apps/core/internal/providerjourney/intake.go` returns exactly `0`. No zero-`TenantID` Resolve remains on the GET path.
- [ ] AC7 — Nil deps fail closed, never as an empty list: `cd apps/core && go test ./internal/providerjourney/ -run '^TestCoreGetIntakeRequirementsNilDeps$' -count=1 -v` exits 0 and output contains exactly 1 `--- PASS: TestCoreGetIntakeRequirementsNilDeps` line. The named test asserts nil `Engine` and nil industry reader each return `codes.Unavailable` with message `intake unavailable`.
- [ ] AC8 — POST unchanged: `cd apps/core && git diff --stat HEAD -- apps/core/internal/providerjourney/evidence.go` shows no diff to `evidence.go` from this ticket's commits (the file is absent from every landing commit's `git show --stat` for this ticket), and `grep -c "DefaultVertical" apps/core/internal/providerjourney/evidence.go` still returns exactly `1`. The POST's `DefaultVertical` choice and empty-set refusal are untouched.
- [ ] AC9 — Static gates, one gate per box:
  - Box 1: `cd apps/core && go vet ./...` exits 0.
  - Box 2: `cd apps/gateway && npx tsc --noEmit` exits 0.
  - Box 3: `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION 0.
  - Box 4 (QA close bar): `cd apps/core && go test ./internal/providerjourney/ ./internal/server/ -coverprofile=tmp/tkt333-cover.out -count=1` exits 0, with the coverprofile non-empty and total coverage reported in Verification.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- POST/GET vertical asymmetry: after this ticket the GET resolves the tenant's vertical while the POST still validates against `DefaultVertical` (`evidence.go:141`). A tutoring tenant's page will show an empty list, but a submission would be validated against the general list. That is a pre-existing POST posture outside this ticket's scope (Scope: POST unchanged); a follow-up ticket should align the POST to `ResolveVerticalForTenancy` or record why it diverges. Until then, the GET is truthful about the tenancy and the POST is unchanged — the two are not claimed consistent.
- Dependency on TKT-332: this ticket consumes the anonymous-branch condition at `jwt_tenant_interceptor.go:390` and the `DefaultTenantSlug` precedence. If TKT-332's branch shape changes before this ticket implements, the pinned line numbers must be re-verified by execution (as TKT-332's pass 2 did), not assumed.
- `ResolveVerticalForTenancy` floors a non-empty unmappable industry to `VerticalGeneral` (non-empty). A tenant with a legacy industry label therefore sees the business list on GET — fail-closed toward proof, never toward the empty list — but the implementer must not "fix" that floor here; it is TKT-103d's rule.
- The new `Deps` seam is wired from `tenantDir`, which is nil when no DB handle exists (no-infra mode). The nil-reader → `UNAVAILABLE` mapping keeps that mode fail-closed; the QA review should confirm no boot path panics on the nil seam.

## Files touched (TKT-333)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-333-tenant-vertical-get-intake-requirements.md` | New draft ticket (this file) | pending (draft cut commit) |
| `apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` | GET handler reads `req.tenantSlug` and threads it into `ProviderJourneyCallContext` (mirror POST) | pending (implementer) |
| `apps/gateway/src/provider-journey/provider-journey.service.spec.ts` | Named GET slug-forward case (caller `x-tenant-slug` never survives) | pending (implementer) |
| `apps/core/internal/server/jwt_tenant_interceptor.go` | Add `GetIntakeRequirements` to the anonymous-branch condition (`:390`); shared TKT-332 resolution | pending (implementer) |
| `apps/core/internal/providerjourney/intake.go` | Tenancy read + `ResolveVerticalForTenancy` + `AssessIntake(true, set, nil)`; delete zero-`TenantID` platform-default read | pending (implementer) |
| `apps/core/internal/providerjourney/service.go` | Add `TenantIndustryReader` seam to `Deps` (single pinned method) | pending (implementer) |
| `apps/core/internal/server/server.go` | Wire the new `Deps` seam from `tenantDir` in pjDeps (`:1521`) | pending (implementer) |
| `apps/core/internal/providerjourney/intake_test.go` | New named tests: tutoring empty, general non-empty, unknown generic deny, nil deps | pending (implementer) |
| `apps/core/internal/server/jwt_tenant_interceptor_test.go` | New `TestAnonymousGetIntakeDefaultSlugTakesPrecedence` (AC4) | pending (implementer) |
| `apps/core/internal/providerjourney/evidence.go` | Explicitly UNCHANGED — POST posture including `DefaultVertical` (`:141`) and empty-set refusal (`:142-144`) | n/a (no edit) |
| `proto/csprng/provider/v1/provider.proto` | Explicitly UNCHANGED — no new RPC, no request tenancy field | n/a (no edit) |
| `apps/web/src/lib/provider-journey/api.ts` | Explicitly UNCHANGED — `fetchIntakeRequirements`/`IntakeResponse` consumed as fixed | n/a (no edit) |
| `apps/gateway/src/provider-journey/backends.ts` | Explicitly UNCHANGED — overwrite-last `x-tenant-slug` leg (`:135`) reused as landed | n/a (no edit) |
