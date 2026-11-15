<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-367 — Models suite pre-existing red at HEAD (TKT-331g list drift + rbac-rls guard shape + pgtest venue `btree_gist`) — unblocks TKT-365b AC2

- **Type:** bugfix
- **Priority:** P4
- **Tags:** backend, database, security
- **Status:** draft
- **Responsible agent:** security (owns the pre-implementation guard ruling — the standing blocker; promotion pre-flight is owed before any dispatch; the user owns the dispatch act)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); (pending) security (guard ruling — pre-implementation, binding); (pending) backend-dev (implementer); (pending) backend-testing (suite rerun + coverage); (pending) backend-lead (code review, A floor — full review, not the narrow path); (pending) backend-lead (closer); (pending) database-lead (venue half, only if the post-re-provision probe shows the database lane owes an action); (pending) project-manager (index mirror at flips)
- **Created:** 2026-11-16
- **Linked sessions:** `docs/sessions/2026-11-16.md` (section `2026-11-16T00:51:49+08:00` — build landed, flags owed; section `2026-11-16T00:56:25+08:00` — backend-testing TESTING-FAIL verdict, the eight failing test names, the `:76` correction, the recommended disposition)
- **Linked tickets (cross-references, never edits):** [TKT-365b](TKT-365b-plan-registry-public-plans.md) (open — AC2 `go test ./internal/models/... -count=1` exits 0; AC2 records **not-green at HEAD** until this lands and the full models suite reruns green) · [TKT-331g](TKT-331g-async-post-activation-sync.md) (done — landed `ProviderActivationOutbox` + migration `000047_provider_activation_outbox` on 2026-11-09) · [TKT-316h](TKT-316h-saas-connect-subscriptions.md) (done — disclosed the same pre-existing list-drift class at HEAD, never fixed there) · [TKT-365](TKT-365-platform-stripe-catalog-family.md) (family parent, draft)

> **Status posture (binding on every reader).** `Status: draft`. This ticket is **not dispatched, not promoted, not built**. The ACs are unticked and stay unticked until an implementation exists and a reviewer ticks them. Promotion runs the draft pre-flight first (two read-only lanes, every AC pass bar executed, fix then re-review until ACCEPT, max 10 passes — AGENTS.md → Ticket-first workflow, TKT-258). The dispatch is the user's explicit ruling at a HEAD, never an agent's.

## Goal

The pre-existing red in `apps/core/internal/models` at HEAD `9c0109a1a` is cleared with the narrowest possible footprint so [TKT-365b](TKT-365b-plan-registry-public-plans.md)'s **AC2** (`grep -n 'Plan' apps/core/internal/models/public.go` shows the registration; `go test ./internal/models/... -count=1` exits 0) can go green: the stale 25-name list-drift literals are bumped to the live 26/13 counts, the two rbac-rls guard assertions' treatment of `ProviderActivationOutbox.TenantID` is **ruled by the `security` lane first** and implemented exactly as ruled, and the `TestEnsureTenantMissingTablesConvergesScratchSchema` venue gap is dispositioned by the devops-routed pgtest re-provision — referenced here, never duplicated or bypassed. No schema change, no migration, no change to the outbox payload contract, no production behavior change; the change is test-only under ruling Option A, or test-only plus a mechanical struct-field rename under ruling Option B.

**Linkage (verbatim rule):** unblocks TKT-365b AC2 — **TKT-365b records AC2 as not-green at HEAD until this lands and the full models suite reruns green.**

## Background / context

TKT-365b's QA ladder came back TESTING-FAIL at HEAD `df808c0f4` (backend-testing, recorded 2026-11-16T00:56:25+08:00): `go test ./internal/models/ -count=1` exits 1 with **eight failing tests, zero attributable to TKT-365b's logic** — four stale-literal list-drift failures rooted in TKT-331g's `ProviderActivationOutbox` (migration `000047_provider_activation_outbox.up.sql`, shipped `tenant_id TEXT NOT NULL` by design, header: "Tenancy is the schema (search_path), never a column and never RLS — tenant_id is the event payload's tenant key, mirrored from AuditLogOutbox"), three dev-DB (5432) list-drift failures, and one venue failure. TKT-365b is dispatched and its QA ladder cannot complete green through no fault of its own slice. The user ruled 2026-11-16 (verbatim decision): **"Cut a narrow fix ticket (Recommended)"** — option (i) of backend-testing's recommended disposition (option (ii), an AC2 waiver recorded by the closer, is not taken). The user's second ruling of the same date routes the pgtest `btree_gist` re-provision to **devops** as separate work — this ticket references it and never duplicates or bypasses it.

Evidence anchors (all re-measured at cut HEAD `9c0109a1a`, 2026-11-16):

- `apps/core/internal/models/provider_activation_outbox.go` — `ProviderActivationOutbox.TenantID string \`bun:"tenant_id,notnull,type:text"\`` (the literal field both guards reject)
- `apps/core/internal/models/audit_bun.go:51` — `AuditLogOutbox.RoutingTenant string \`bun:"tenant_id,..."\`` (the precedent: same column semantics, passes the guards only because the Go field is not named `TenantID`)
- `apps/core/internal/models/tenant.go` — `TenantModels()` registration order (verification owed at implementation for the `itestTenantTables` order note)
- `apps/core/internal/models/public.go` — `PublicModels()` live count is 13 at HEAD (12 + TKT-365b's additive `(*Plan)(nil)`); the stale literal at `membership_verification_test.go:76` is now fatal at slice HEAD, never at base
- migration `000047_provider_activation_outbox.up.sql` — `tenant_id TEXT NOT NULL`, header line "Tenancy is the schema (search_path), never a column and never RLS"
- `git log --oneline -3` at cut: `9c0109a1a docs(tkt-365b): record table-schemas rider attribution ruling` · `8afeac279 docs(session): record TKT-365b test-ladder verdict and AC2 disposition ask` · `df808c0f4 docs(session): record TKT-365b build landing, flags, and QA dispatch`

## Scope

- In scope (exactly these; nothing else):
  1. **Stale list-drift — the four list bumps.** Live counts are 26 (TenantModels) and 13 (PublicModels):
     - `apps/core/internal/models/tenant_integration_test.go:47` — `itestTenantTables` gains `"provider_activation_outbox"` (25→26; append at the end of the slice to match `TenantModels()` order for diagnosability — verify order at implementation)
     - `apps/core/internal/models/models_test.go:113` — the `names` slice in `TestQualifiedTenantTableNames` (func at `:104`) gains `"provider_activation_outbox"` (25→26); `len(names)` at `:116` then resolves 26 with **no edit to the comparison logic** — the `len(models) != len(names)` check at `:115` needs no change
     - `apps/core/internal/models/membership_verification_test.go:73` — `want 25` → `want 26` (`TenantModels()`), comment updated to name TKT-367 (existing attribution style kept)
     - `apps/core/internal/models/membership_verification_test.go:76` — `PublicModels() want 12` → `want 13` (slice-induced stale literal: TKT-365b's additive `PublicModels()` `Plan` registration moved the live count 12→13; the literal predates TKT-365b — making the bump mandatory for the suite to go green, not optional)
  2. **Stale guards — ruled BEFORE implementation, never by an implementer.** `TestMembershipHasNoTenantIDOnPerTenantTables` (`apps/core/internal/models/membership_test.go:273`, per-tenant loop at `:276–:296`, literal `hasFieldNamed` checks at `:288–:292`) and `TestTenantTableHasNoTenantIDColumn` (`apps/core/internal/models/models_test.go:72`, literal checks at `:90–:93`) both REJECT `ProviderActivationOutbox` declaring `TenantID`, citing rbac-rls §3.1 / §3.3. The guard design is ruled by the `security` lane (pre-implementation step, this ticket's first Plan step): either **Option A — mirror the `Orgs` exemption** (an explicit `ProviderActivationOutbox` early return in BOTH guards, mirroring the TKT-317 `Orgs` pattern, treating the outbox `tenant_id` as a payload routing key, never tenant addressing — the `AuditLogOutbox.RoutingTenant` precedent), or **Option B — align the model to `RoutingTenant`** (rename the Go struct field `TenantID` → `RoutingTenant`; bun tag byte-identical, column unchanged, no migration). Neither implementer decides; the ruling row lands in `## Decision log` before any implementation commit.
  3. **Venue — referenced, never duplicated or bypassed.** `TestEnsureTenantMissingTablesConvergesScratchSchema` (`apps/core/internal/models/tenant_missing_tables_test.go:44`) needs `btree_gist` on pgtest 15432; probe at 2026-11-16 shows only `age 1.8.0`, `plpgsql`, `vector 0.8.6` (SQLSTATE 42704 on the gist opclass). The venue re-provision is **devops-routed per the user's second ruling (2026-11-16)** and lands as its own work stream. This ticket carries it as a `## Prerequisites` entry with a stop line; its AC references that work and is never satisfied by improvisation.

- Out of scope / non-goals:
  - Any schema change, migration edit, or `000047` change; the outbox payload contract and `UNIQUE(provider_id)` are untouched
  - TKT-365b's `Plan` model, the `PublicModels()` registration, and TKT-365b's AC2 tick itself (owned by TKT-365b's closer; this ticket only unblocks it)
  - The pgtest venue re-provision itself (devops-routed; this ticket only probes and waits)
  - `internal/journey` `TestBunAdapterIntegration` and `internal/server` `TestComposedSearch*` — pre-existing reds disclosed elsewhere, not this ticket's
  - Any TKT-365b AC2 waiver (option (ii) — rejected by ruling), any re-levelling of TKT-365b, any reopening of the closed TKT-331g close
  - Drive-by refactors, reformatting of untouched lines, comment churn beyond the one-line attribution updates the bumps carry
  - Editing `apps/core/internal/models/tenant_missing_tables_test.go:44` to skip, t.Skip, or weaken the assertion — the test is correct against a correctly-provisioned venue; the venue is the defect

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. At cut HEAD `9c0109a1a` (and identically at base `3cd8ac2a4`): `cd apps/core && go test ./internal/models/ -count=1`
2. Expected: exit 0 — the package suite green.
3. Actual: exit 1 — **eight failing tests**, zero attributable to TKT-365b's logic (backend-testing verdict, 2026-11-16T00:56:25+08:00; build lane ran two detached worktrees at base and slice HEAD):

The eight verbatim failing test names:

1. `TestMembershipHasNoTenantIDOnPerTenantTables/per-tenant/ProviderActivationOutbox` — `membership_test.go:273` — "must not declare a TenantID field per rbac-rls.md §3.1"
2. `TestTenantTableHasNoTenantIDColumn/ProviderActivationOutbox` — `models_test.go:72` — "must not declare a TenantID field per rbac-rls.md §3.3"
3. `TestQualifiedTenantTableNames` — `models_test.go:104`/`:113` — `TenantModels() has 26 entries, want 25`
4. `TestTenantMembershipStillInTenantModels` — `membership_verification_test.go:61` — at base and HEAD: `:73` "TenantModels() has 26 entries, want 25"; **at slice HEAD additionally**: `:76` "PublicModels() has 13 entries, want 12"
5. `TestEnsureTenantSchemaCreatesTablesInTenantSchemaOnly` — `tenant_integration_test.go:163` — `schema %q has 26 tables, want 25` (the `itestTenantTables` count assertion at `:126–:127`)
6. `TestEnsureTenantSchemaIdempotentAndConvergesEmptySchema` — `tenant_integration_test.go:186` — same assertion fires twice
7. `TestNewTenantDBRuntimeScoping` — `tenant_integration_test.go:601` — the `itestTenantTables` count assertion on the runtime-scoping path
8. `TestEnsureTenantMissingTablesConvergesScratchSchema` — `tenant_missing_tables_test.go:44` — SQLSTATE 42704 (`btree_gist` absent on pgtest 15432; extension probe 2026-11-16: `age 1.8.0`, `plpgsql`, `vector 0.8.6` only; the test header's "venue carries the extensions already installed" claim is stale vs the disposable emptyDir venue)

**Baselines (two-worktree verification).** The build lane verified the identical 8-test failure set at base `3cd8ac2a4` and at slice HEAD `df808c0f4` from two detached worktrees. **Correction recorded by backend-testing (2026-11-16T00:56:25+08:00, overriding the build report):** the "identical at base and HEAD" claim is exact only at test-name granularity — `TestTenantMembershipStillInTenantModels` **ALSO fires at slice HEAD at `:76`** (`PublicModels() has 13 entries, want 12 — this slice adds no model`), caused by TKT-365b's own additive `(*Plan)(nil)` `PublicModels()` registration. Not a defect of the slice; a stale literal the slice left standing whose fatality is slice-induced; folding it in here is mandatory for the suite to go green and is never cited as identical.

**Expected:** `go test ./internal/models/ -count=1` exits 0 with the eight tests above PASS (after the four bumps, the ruling-conformant guard change, and the Prerequisite venue probe).
**Actual:** exit 1, eight failing tests, none caused by TKT-365b.
**Reproduces on:** any host with the 5432 dev DB reachable (tests 1–7 fail on count/guard assertions regardless of credentials; suite ran at `df808c0f4` and HEAD `9c0109a1a`); test 8 reproduces against pgtest 15432 as probed 2026-11-16.

**The fix** — the steps taken, with exact file:line anchors (the implementer pastes the landed diff at close):

1. Four list-drift literals (Scope 1): append `"provider_activation_outbox"` at `tenant_integration_test.go:47` and `models_test.go:113`; `membership_verification_test.go:73` `got != 25` → `got != 26`; `membership_verification_test.go:76` `got != 12` → `got != 13` (+ one-line attribution comment updates to name TKT-367). No comparison logic changes anywhere.
2. Guards (Scope 2): implement **exactly** what the `security` ruling records — either the two `ProviderActivationOutbox` early-returns (`membership_test.go` per-tenant loop, `models_test.go`) mirroring the `Orgs`/TKT-317 exemption shape, or the `TenantID`→`RoutingTenant` struct-field rename at `provider_activation_outbox.go` (+ reference sites updated compile-green; the `bun:"tenant_id"` tag byte-identical). **Neither option is chosen by an implementer.**
3. Venue (Scope 3): no edit to `tenant_missing_tables_test.go` — the AC is runnable only after the Prerequisite probe passes; otherwise the lane records the missing re-provision and stops.

Production-code change size: **zero** lines under ruling Option A (test-only). Under Option B: the struct field + its Go reference sites — expected to be ≤5 lines of production diff, but the guard semantics are tenant-isolation-adjacent (`rbac-rls` §3.1/§3.3), so **the full QA-stage code review applies regardless of line count** (bugfix risk-escalation rule, AGENTS.md → QA gate workflow). The `git diff --numstat` over production paths is recorded at close; ambiguity counts as more than 5.

## Implementation details

- **Ruling Option A (mirror-the-`Orgs`-exemption).** Add to BOTH guards, directly beside the existing `Orgs` exemption, an early return for `typeNameOf(m) == "ProviderActivationOutbox"`, comment citing: (a) the security ruling's dated `## Decision log` row; (b) `rbac-rls.md` §3.1/§3.3 (the guard's normative source, unchanged); (c) the `AuditLogOutbox.RoutingTenant` precedent (`audit_bun.go:51`) — the column `tenant_id` carries the event payload's tenant key, never tenant addressing; tenancy is the schema (`search_path`), per the `000047` migration header. No production code changes. `git diff --numstat` over production paths = 0.
- **Ruling Option B (align-model-to-`RoutingTenant`).** Rename the struct field `TenantID` → `RoutingTenant` at `provider_activation_outbox.go` (or the ruling's chosen name); the `bun:"tenant_id,notnull,type:text"` tag stays **byte-identical** ⇒ DDL and the `ModelTableExpr` mapping unchanged; `TestTenantModelsParityWithTenantTemplate` stays green; `schema-erd.md` needs no refresh (no DDL change). Go reference sites updated compile-green: grep `ProviderActivationOutbox` repo-wide at implementation (expected sites: `provider_activation_outbox.go` itself; `providerjourney/auto_release.go` outbox insert; `internal/providersync` read/write paths; `cmd/provider-sync` — verify and list each in `## Files touched`). No migration is touched; `000047` stands byte-identical.
- **The guard question's boundary — which half is whose.** This ticket owns: implementing the ruling exactly, with zero drift either side. The `security` lane owns: the A/B ruling, its reasoning, and the rbac-rls §3.1/§3.3 reading it rests on. The migration-policy chain is **not re-triggered by either option**: no new table, no new column, no altered constraint, `000047` untouched; if Option B lands, the model diff carries `bun:"tenant_id"` byte-identical so model≡SQL holds and `TestTenantModelsParityWithTenantTemplate` (whose named migration list carries `000047`) proves it in the suite rerun. If Option B turns out to require more than the struct field + reference sites (e.g., wire-contract drift), the implementer stops and reports rather than widens.
- **`itestTenantTables` order.** Bun model registration order (`tenant.go`) is the diagnosability order the slice mirrors; the append lands at the end (`provider_redemption_tokens` is last today) — verify at implementation and keep the comment's "order matches TenantModels" claim true.
- **`membership_verification_test.go` comments.** The `want 25` → `want 26` edit updates the trailing comment to `TKT-367 (+provider_activation_outbox)`; the `want 12` → `want 13` edit updates the comment to name TKT-365b's additive `PublicModels()` `Plan` registration (the honest attribution — never rewrite the stale text, amend attribution by addition in the comment line itself is sufficient for a literal constant; the stale literal is the defect being fixed, and its fix is the edit).
- **Venue Prerequisite (never improvised).** Probe command: `psql "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable" -c "SELECT extname FROM pg_extension WHERE extname = 'btree_gist';"` ⇒ exactly 1 row. WHO provisions: **devops**, per the user's second ruling 2026-11-16 (pgtest pod re-creation with `btree_gist` pre-installed; the venue's data is pod-scoped `emptyDir` so re-creation wipes it — that is the sanctioned reset). HOW: the devops lane's re-provision work stream, referenced by this ticket — its completion evidence lives there, not here. STOP LINE (this lane): if the probe returns 0 rows or the venue is unreachable, the lane records the missing re-provision in `## Verification` and **stops** — never re-creates the pod inline, never installs the extension by hand on the shared venue, never points any test at 5432, never `t.Skip`s, never edits the test to tolerate the gap, never provisions a private venue. The `database-lead` is named on the lifecycle only for the case where the post-re-provision probe shows a database-lane action owed (e.g., the venue carries the extension but the `csprngtest` database ACL blocks the scratch schema path); otherwise the database-lead stays uninvoked.
- **Migration-policy conformance (explicit note).** This ticket makes **no schema change**: no Bun model struct meaning changes (Option B renames a Go field only), no `migrations/` edit, `000047` untouched, `schema-erd.md` untouched. The Go-first chain (model → register → SQL pair, one commit) is not triggered. Model≡SQL parity is preserved by construction and re-proven by `TestTenantModelsParityWithTenantTemplate` in the suite rerun.

## Prerequisites

- **WHAT infra:** pgtest scratch Postgres (port **15432**, never 5432 — 5432 is the durable cluster; the isolation port split exists so assertions on 15432 mean something), role `csprngtest_app`, database `csprngtest`, env `CSPRNG_RLS_TEST_DATABASE_URL` for env-honoured suites; the specific extension owed is **`btree_gist`** (present on the 5432 dev cluster today; absent on the disposable emptyDir-backed 15432 venue as probed 2026-11-16: only `age 1.8.0`, `plpgsql`, `vector 0.8.6`).
- **HOW to reach it:** `pg_isready -h localhost -p 15432` (liveness) + the `psql … \dx`-class probe above (extension inventory). The devops lane owns the re-provision; the implementing lane probes read-only and never mutates the venue.
- **WHO provisions:** devops (user's second ruling, 2026-11-16) — separate work stream, separate ticket/dispatch; this ticket does not own, duplicate, or verify it beyond the read-only probe.
- **STOP LINE:** venue absent/extension missing ⇒ record, stop, escalate to the Supervisor; never touch 5432, never improvise, never weaken the test. If the re-provision never lands, this ticket's venue AC stays blocked (not failed), TKT-365b's AC2 stays not-green, and the blocker is surfaced at the next user touchpoint — honestly, never silently.

## Plan

1. **Pre-implementation (owner: security):** the guard ruling, recorded as a dated `security` row in `## Decision log` — Option A vs Option B, with reasoning against rbac-rls §3.1/§3.3 and the `AuditLogOutbox` precedent; the row lands **before** any implementation commit. Implementation does not start without it. (If the ticket is still `draft` when picked up, the draft promotion pre-flight runs first — two read-only lanes, every AC pass bar executed, max 10 passes.)
2. **Implementation (owner: backend-dev):** apply the four list-drift literals; implement the guard exactly per the ruling; `go build ./...` exit 0; the touched-package suite green in the same change; commit by explicit pathspec with `Refs: TKT-367`.
3. **Venue probe (owner: backend-dev, read-only):** run the `## Prerequisites` probe; if absent, record and stop (Plan step 4 continues with the venue AC blocked; everything else may proceed).
4. **Suite rerun + coverage (owner: backend-testing):** `go test ./internal/models/ -count=1` exit 0 (the eight verbatim names replaced by PASS); `go test ./internal/models/ -coverprofile=coverage.out` + `go tool cover -func=coverage.out` — internal/ ≥60%; `go vet ./...` exit 0; `go tool staticcheck -checks SA1019` on touched packages exit 0; paste outputs in `## Verification`.
5. **QA gate (owner: testing + QA agents + team lead):** suite + static + **team lead code review — full review, `A` floor, never the implementer** (RLS-adjacent guard semantics escalate regardless of line count); grade + per-criterion findings in `## Audit`.
6. **Lead close-out (owner: backend-lead):** verify 100% ACs ticked, all commits landed with `Refs: TKT-367`, QA green cited from `## Audit`; close verdict + SHAs recorded; `Status` flips in the same commit; the `project-manager` mirrors the README index row in that same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-16 | Cut as TKT-367 (next free numeric; `ls docs/tickets/TKT-367*` → none; no README row) per the user's 2026-11-16 ruling **"Cut a narrow fix ticket (Recommended)"** — option (i) of backend-testing's Recommended disposition | The models suite is red at HEAD for reasons orthogonal to TKT-365b; TKT-365b's AC2 cannot be green and option (ii) (a closer-recorded AC2 waiver) was not taken — the user chose the narrow fix ticket. The ruling is verbatim and binding on the disposition; the cut is authorized now | Option (ii) AC2 waiver (rejected by the same ruling — the literal drift class is mechanical and checkable; waiving would normalise stale-guard failures); fold into TKT-365b's slice (rejected: TKT-365b is open and mid-QA — absorbing a cross-lane pre-existing red mid-ladder violates one-ticket-one-lane and redo's its QA); reopen TKT-331g (rejected: closed tickets never reopen — the guard/literals drift is fixed forward here); enlarge this ticket to the internal/journey/internal/server pre-existing reds (rejected: different lanes, different owners — disclosed at TKT-316h and the 2026-11-15 session, never this slice) |
| 2026-11-16 | Type `bugfix`, Priority P4, Status `draft` | Type: the house `- **Type:**` vocabulary is `feature \| bugfix \| patch \| docs \| research` — `bugfix` is the corpus token; bare `fix` appears nowhere in the index or a ticket header (AGENTS.md's "`fix` ticket" prose is the generic name for this class). Priority P4 per the user's explicit ruling (2026-11-16); the band semantics sit closer to P5 (build/CI/venue enablement) — re-levelling is the user's act alone, never the cutter's; priority never overrides the QA gate, the ACs, or a recorded blocker. Status draft per the ticket-first workflow: the draft pre-flight (TKT-258, two read-only lanes, every AC pass bar executed, max 10 passes) is owed before dispatch, and dispatch itself is the user's ruling at a HEAD | Type `fix` (rejected: outside the template vocabulary and every index row — would break corpus consistency for zero gain); P5 (rejected: the user ruled P4; silently substituting a band is re-levelling, and only the user may do it — recorded here and never silently); Status open (rejected: promotion requires the pre-flight ACCEPT at one HEAD; cutting `open` would dispatch without the loop and without the user's dispatch act) |
| 2026-11-16 | Guard treatment deferred to a `security`-lane ruling BEFORE implementation — Option A (mirror-the-`Orgs`-exemption) vs Option B (align-model-to-`RoutingTenant`); neither implementer decides | The two guards (`membership_test.go:273` / `models_test.go:72`) reject the literal `TenantID` field name per rbac-rls §3.1/§3.3; the outbox `tenant_id` is the event payload's tenant key (000047 header: "Tenancy is the schema, never a column, never RLS — tenant_id is the event payload's tenant key, mirrored from AuditLogOutbox"); `AuditLogOutbox.RoutingTenant` passes the guards only by field-name accident. Whether the name or the guard is wrong is a security-guard semantics call (tenant-isolation-adjacent), not a build-lane call — mirroring TKT-317's `Orgs` precedent adjudications | Implementer picks Option B because "rename is easy" (rejected: the guard question is exactly the tenant-isolation-adjacent judgement the security lane owns; an implementer deciding it decides RLS semantics by typing); implementer picks Option A (rejected: same reasoning); no ruling, exempt the guard with a TODO (rejected: a TODO in a guard is the guard's defeat, and an unnamed decision is an unauditable one) |
| 2026-11-16 | The `:76` literal (`PublicModels() want 12` → `13`) is folded into this ticket's scope as slice-induced stale | backend-testing corrected the build lane's "identical at base and HEAD" claim (recorded 2026-11-16T00:56:25+08:00): `TestTenantMembershipStillInTenantModels` fires at `:76` **only at slice HEAD**, because TKT-365b's additive `PublicModels()` `Plan` registration moved the live count 12→13. The literal predates TKT-365b; the failure is slice-induced; the bump is mandatory, never optional, and its attribution comment names TKT-365b honestly | Claiming "identical at base and HEAD" (rejected: backend-testing's correction overrides the build report — recording it verbatim preserves the audit trail); ticketing `:76` separately (rejected: same test, same file, same class — one narrow ticket); leaving `:76` for TKT-365b's closer (rejected: it is a list-drift literal of exactly the class this ticket exists to fix; the closer's tick of AC2 requires this to be green anyway) |
| 2026-11-16 | Venue (`TestEnsureTenantMissingTablesConvergesScratchSchema`) is referenced, never fixed here; the Prerequisite stop line forbids re-creating the pod inline | The 15432 venue is an emptyDir-backed disposable venue; `btree_gist` is absent as probed 2026-11-16 (`age 1.8.0`, `plpgsql`, `vector 0.8.6` only; SQLSTATE 42704). The user's second ruling (2026-11-16) routes the pgtest re-provision to **devops** as separate work; recreating the pod here would wipe venue state other lanes may hold and would answer a ruling with an action it did not authorise. This ticket probes read-only and either unblocks on the re-provision or stops honestly | Installing `btree_gist` by hand on the shared venue (rejected: hand-mutating a shared, emptyDir-scoped venue without the provisioning ruling destroys determinism and any lane's staged state; the re-provision is the sanctioned reset); pointing the test at 5432 (rejected: house-rules venue rule — 5432 is durable; isolation assertions there assert nothing; and the ticket's own Prerequisite forbids it); weakening/skipping the test (rejected: the test is correct against a correctly-provisioned venue; the venue is the defect) |
| 2026-11-16 | Migration policy: **no schema change** — test-only (Option A) or test-only + mechanical struct-field rename (Option B); `000047` and `schema-erd.md` untouched; model≡SQL re-proven by the parity gate | Migration-policy §1 Go-first triggers on schema changes; neither option alters DDL. Option B keeps `bun:"tenant_id"` byte-identical, so `TestTenantModelsParityWithTenantTemplate` stays green and the model≡SQL invariant is preserved mechanically, not by assertion | A "corrective" migration to rename the column (rejected: renames `tenant_id`→anything would break the 331g/331q delivery contract byte-for-byte — the payload and column name are the interface); editing `000047` (rejected: landed migrations are never rewritten — history); adding `schema-erd.md` churn (rejected: no DDL moved) |
| 2026-11-16 | AC2 of TKT-365b unblocked by this ticket's landing — TKT-365b records AC2 as **not-green at HEAD** until this lands **and the full models suite reruns green**; TKT-365b is never edited by this ticket | The linkage is one-directional: this ticket fixes the drift; TKT-365b's closer ticks AC2 with pasted evidence after the suite reruns green. Editing TKT-365b from this lane would be another lane's ticket edit; the handoff is the README index + this Goal line + the session log, nothing else | Ticking TKT-365b's AC2 here (rejected: AC ticks are the owning closer's act with pasted evidence — never another lane's); flipping TKT-365b's Status (rejected: same) |

## Acceptance criteria

ACs stay unticked at cut; none of these commands is run at cut time. Every AC carries its own pass bar; no AC requires a manual eyeball check; no AC may be satisfied by opening another ticket.

- [ ] AC1 — `itestTenantTables` carries the outbox: `grep -n '"provider_activation_outbox"' apps/core/internal/models/tenant_integration_test.go` exits 0 and the match is inside the `itestTenantTables` slice literal (the `:47` var), with the slice length 26.
- [ ] AC2 — `TestQualifiedTenantTableNames` names list carries the outbox: `grep -n '"provider_activation_outbox"' apps/core/internal/models/models_test.go` exits 0 and the match is inside the `names` literal at `:113`; the `len(models) != len(names)` comparison at `:115` is byte-unchanged.
- [ ] AC3 — `TenantModels()` count expectation bumped: `grep -n 'got != 26' apps/core/internal/models/membership_verification_test.go` exits 0 (the `:73` assertion and its comment now name TKT-367).
- [ ] AC4 — `PublicModels()` count expectation bumped: `grep -n 'got != 13' apps/core/internal/models/membership_verification_test.go` exits 0 (the `:76` assertion and its comment now name TKT-365b's additive `Plan` registration).
- [ ] AC5 — The security guard ruling is recorded before any implementation commit: the `## Decision log` carries a dated row authored by `security` naming Option A or Option B with reasoning; the row's landing commit is an ancestor of the first implementation commit (`git merge-base --is-ancestor <ruling-commit> <implementation-commit>` exits 0).
- [ ] AC6 — The guard implementation matches the ruling exactly (neither option applied without it; never both, never a hybrid). Pass bar, Option A: `grep -n 'ProviderActivationOutbox' apps/core/internal/models/membership_test.go apps/core/internal/models/models_test.go` shows the exemption in **both** files. Pass bar, Option B: `grep -rn 'ProviderActivationOutbox' apps/core --include='*.go' | grep -v '_test.go' | grep -E '\.TenantID|TenantID string'` returns no matches, and `grep -n 'tenant_id' apps/core/internal/models/provider_activation_outbox.go` shows the bun tag byte-identical to HEAD.
- [ ] AC7 — Venue disposition recorded: the `## Verification` block carries the read-only probe output (`SELECT extname FROM pg_extension WHERE extname='btree_gist'` ⇒ 1 row) AND the test green, OR the probe shows 0 rows and this AC is recorded **blocked** with the devops re-provision named (never ticked, never bypassed, never worked around).
- [ ] AC8 — The full models suite is green at the landing HEAD: `cd apps/core && go test ./internal/models/ -count=1` exits 0 — the eight verbatim failing test names from `## Reproduction` all PASS; output pasted in `## Verification`.
- [ ] AC9 — `go vet ./...` exits 0 (module root) and `go tool staticcheck -checks SA1019` on the touched packages exits 0.
- [ ] AC10 — Landing commits carry the ticket footer: `git log --format='%H %s' --grep='TKT-367'` lists every commit landing this slice, each with `Refs: TKT-367` in the body; `git diff --stat <pre-implementation-HEAD>..<landing-HEAD>` touches only `## Files touched` paths.
- [ ] AC11 — Code review lands at `A` or `A+` by `backend-lead` (full review, RLS-adjacent regardless of line count); `## Audit` carries the grade row; doc-integrity gate exits 0 as the final gate; only then `Status` flips at close by the team lead, with commit SHAs.
- [ ] AC12 — No out-of-scope file is touched: `git diff --name-only <pre-implementation-HEAD>..<landing-HEAD>` is a subset of `## Files touched` (recorded at close).

## AC waivers

None at cut. (The table is omitted; no unticked AC may carry a waiver until close, and only with the double halves recorded — inline token plus this section's row.)

## Verification

Commands to run at close (pasted outputs required; none run at cut):

```
cd apps/core && go test ./internal/models/ -count=1          → exit 0 (AC8; eight names PASS)
cd apps/core && go test ./internal/models/ -coverprofile=coverage.out && go tool cover -func=coverage.out  → internal/ total ≥60%
go vet ./...                                                 → exit 0
go tool staticcheck -checks SA1019 ./internal/models/...     → exit 0
psql "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable" -c "SELECT extname FROM pg_extension WHERE extname='btree_gist';"  → 1 row (AC7) or 0 rows ⇒ blocked, recorded, stopped
node scripts/gate-doc-integrity.mjs                          → exit 0, REGRESSION 0 (final gate)
```

Cut-time state (2026-11-16, HEAD `9c0109a1a`): the suite is red — the eight verbatim names in `## Reproduction`, evidenced by the two-worktree build-lane verification at base `3cd8ac2a4` and slice HEAD `df808c0f4` and by the backend-testing TESTING-FAIL verdict (session `2026-11-16T00:56:25+08:00`). Nothing here has been re-run at cut.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-16 | project-manager | Cut — docs-only; gates at cut recorded in the session log | Draft filed; no build, no QA lanes yet; Status stays `draft`; ACs unticked |
| <at build> | <backend-testing> | QA gate: `cd apps/core && go test ./internal/models/ -count=1 -coverprofile=coverage.out` | <exit 0 + summary; coverage %> |
| <at build> | <qa agent> | Static gate: `go vet ./...` + `go tool staticcheck -checks SA1019` (touched packages) | <exit 0> |
| <at build> | <backend-lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence; full review, RLS-adjacent> |
| <at build> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0> |
| <at build> | <backend-lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, Status → done, TKT-365b AC2 unblock record> |

## Files scoped (in-scope at cut — nothing else may move)

| File | Change | Class |
| ---- | ------ | ----- |
| `apps/core/internal/models/tenant_integration_test.go` | `itestTenantTables` gains `"provider_activation_outbox"` (:47) | test |
| `apps/core/internal/models/models_test.go` | `names` gains `"provider_activation_outbox"` (:113); `TestTenantTableHasNoTenantIDColumn` exemption (Option A only) | test |
| `apps/core/internal/models/membership_verification_test.go` | `:73` `want 25→26`; `:76` `want 12→13` | test |
| `apps/core/internal/models/membership_test.go` | `TestMembershipHasNoTenantIDOnPerTenantTables` exemption (Option A only) | test |
| `apps/core/internal/models/provider_activation_outbox.go` | `TenantID` → `RoutingTenant` (Option B only) | production (rename only) |
| (Option B reference sites) | compile-green updates, listed at implementation in `## Files touched` | production |
| `docs/tickets/TKT-367-models-suite-preexisting-red.md` | this ticket | docs |
| `docs/tickets/README.md` | index row (cutter at cut; PM at flips) | docs |

Out: `apps/core/migrations/**`, `schema-erd.md`, `plans_bun.go`, `public.go`, all of TKT-365b's paths, `tenant_missing_tables_test.go` (never edited — the venue is the defect), any foreign lane's dirty paths.

## Risks / open questions

- **Security-ruling latency blocks everything.** Risk: an implementer under delivery pressure "just picks" an option. Mitigation: the ticket's first Plan step is the ruling; ACs 5/6 are the tripwire; if no ruling lands, the implementer stops and the Supervisor escalates to the user with the two options restated verbatim — never a unilateral call. Removal trigger for the hold: the dated security decision-log row.
- **Venue re-provision never lands.** AC7/AC8 stay blocked; TKT-365b's AC2 stays not-green; the blocker surfaces at the next user touchpoint (never silently). The implementing lane must not "make do". Mitigation: the stop line is absolute; escalation path named.
- **Option B ripple beyond expectation.** If the rename reaches further than the struct + grep-located reference sites (e.g., a serialization format somewhere embeds the Go field name), the lane stops and reports — the payload contract (`{"provider_id": …, "tenant_id": …}`) is byte-frozen and must not move. Mitigation: grep inventory published in `## Verification` before the rename commits.
- **`:76` scope- creep accusation.** Someone may read folding TKT-365b's `PublicModels()` literal as "365b's work". Recorded here so the audit trail is complete: it is the same list-drift class, the failure is slice-induced, backend-testing's correction is on the record, and leaving it means AC8 can never pass — fold-in is mandatory, never optional.
- **Shared tree.** 286 paths dirty at cut; every commit by this lane is explicit-pathspec only; no foreign hunk is ever staged; a foreign entangled hunk escalates, never reverts.
- **Pre-flight friction.** The draft pre-flight may find AC defects; fix → re-review, max 10 passes; if all 10 reject, this ticket closes permanently with rejection reasoning recorded and the index mirrored — at which point TKT-365b's AC2 disposition returns to the user for re-ruling. (Unwanted, but honest.)
- **Open question owed to the user, not to this ticket:** none blocking the cut. The venue re-provision's dispatch (devops, second ruling) is the user's act; this ticket's progress is venue-gated only on its own AC7/AC8.

## Files touched (TKT-367)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-367-models-suite-preexisting-red.md` | Cut (this ticket) | (cut commit — see session log) |
| `docs/tickets/README.md` | Index row opened (`draft`) | (cut commit) |

(Rows are appended at each landing with the commit SHA; append-only, never rewritten.)
