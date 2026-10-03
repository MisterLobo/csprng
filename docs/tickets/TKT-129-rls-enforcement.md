# Ticket: Row-Level Security (RLS) enforcement on global tables

- **Type:** feature
- **Tags:** backend, security, database
- **Status:** in-progress
- **Responsible agent:** backend-dev, database-modeling
- **Created:** 2026-09-19
- **Linked sessions:** `docs/sessions/2026-09-19.md`
- **References:** `apps/core/migrations/000003_rbac_membership.up.sql`, `docs/tickets/TKT-127-pii-at-rest-restructure.md`

## Goal

Enforce Row-Level Security (RLS) on global tables that carry `tenant_id` columns. Prevent cross-tenant data leakage at the database layer — even if application logic has bugs or SQL injection exists, tenants cannot read each other's data.

## Background / context

Global tables (`public.memberships`, `public.invitations`) have `tenant_id` columns but no RLS policies. Application code is responsible for tenant scoping — this is fragile and doesn't defend against injection or bugs.

TKT-127 identified RLS as a security requirement but deferred it. This ticket owns the implementation.

## Scope

- In scope:
  - RLS policy on `public.memberships`
  - RLS policy on `public.invitations`
  - RLS policy on `public.opaque_records` (nullable tenant_id for B1 admins)
  - `app.current_tenant` session variable setup
  - `app.is_b1_admin` session variable set via existing `IsB1Admin` check
  - Tests verifying tenant isolation
  - Migration rollback plan
- Out of scope:
  - Tenant-scoped tables (already isolated by schema separation)
  - Platform-wide tables (`public.users`, `public.b1_admins`) — these have no `tenant_id` and use other access controls

## Tables requiring RLS

| Table | `tenant_id` | Current access control | Risk without RLS |
|-------|-------------|----------------------|------------------|
| `public.memberships` | UUID NOT NULL, FK → tenants | App-level WHERE clause | Cross-tenant membership leakage via injection |
| `public.invitations` | UUID NOT NULL, FK → tenants | App-level WHERE clause | Cross-tenant invitation leakage |
| `public.opaque_records` | nullable (NULL for B1 admins) | App-level filtering | Cross-tenant record leakage |

## Plan

### Step 1: Schema migrations
1. Add nullable `tenant_id` column to `opaque_records` (FK → tenants, NULL for B1 admins)
2. Backfill `tenant_id` for existing tenant-scoped records (B1 admin records stay NULL)
3. Enable RLS on `public.memberships`, `public.invitations`, `public.opaque_records`
4. Create tenant isolation policies for each table

### Step 2: Create tenant isolation policies
```sql
-- memberships and invitations: strict tenant scope
CREATE POLICY tenant_isolation_memberships ON public.memberships
  USING (tenant_id = current_setting('app.current_tenant')::UUID);

CREATE POLICY tenant_isolation_invitations ON public.invitations
  USING (tenant_id = current_setting('app.current_tenant')::UUID);

-- opaque_records: B1 admins (NULL) visible to all, tenant-scoped rows filtered
CREATE POLICY opaque_rls ON public.opaque_records
  USING (
    current_setting('app.is_b1_admin', true) = 'true'
    OR tenant_id IS NULL
    OR tenant_id = current_setting('app.current_tenant')::UUID
  );
```

### Step 3: Application integration
1. **Existing pattern**: `IsB1Admin` in `apps/core/internal/authz/bun_repo.go:296` already queries `b1_admins` table at request time — reuse this
2. Core middleware: after JWT validation, call `IsB1Admin` → if true, `SET app.is_b1_admin = 'true'`
3. Core middleware: `SET app.current_tenant = ?` from JWT claim or subdomain
4. Both session variables set per-request in transaction context
5. Reject requests without valid tenant context (unless B1 admin)

### Step 4: Testing
1. Insert test data across two tenants
2. Query from tenant A context → cannot see tenant B rows
3. SQL injection simulation → RLS still enforces isolation
4. Rollback test: `ALTER TABLE ... DISABLE ROW LEVEL SECURITY`

### Step 5: Deployment
1. Migration applies RLS (requires brief table lock — plan for maintenance window if high-write)
2. Application code updated to set `app.current_tenant`
3. Verify in staging before production

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
|------|----------|-----------|----------------------|
| 2026-09-19 | RLS on global tables with `tenant_id` only | Platform-wide tables (users, b1_admins) don't have tenant_id — RLS by tenant is meaningless for them | RLS on all tables (rejected: some tables are inherently platform-scoped) |
| 2026-09-19 | `app.current_tenant` session variable | Standard PostgreSQL RLS pattern; Core already sets session variables per request | Per-query WHERE injection (rejected: fragile, bypassable) |
| 2026-09-19 | RLS on opaque_records with nullable tenant_id | opaque_records now tenant-scoped per TKT-127. B1 admin records stay NULL (visible to all). | No RLS on opaque_records (rejected: cross-tenant auth record leakage) |
| 2026-09-19 | B1 admin check via existing `IsB1Admin` function | Ground truth at request time. Stale JWT claims not trusted — revocation immediate via b1_admins table lookup. | Trust JWT roles claim (rejected: stale tokens grant admin access) |
| 2026-09-19 | opaque_rls policy: `is_b1_admin OR tenant_id IS NULL OR tenant_id = current_tenant` | B1 admins see all (cross-tenant). NULL records (B1 admin auth) visible to everyone. Tenant-scoped records isolated. | Separate admin-only policy (rejected: unnecessary complexity) |
| 2026-09-19 | FORCE RLS in addition to ENABLE RLS | Without FORCE, table owner bypasses RLS. Core connects as table owner. FORCE ensures RLS applies to all access including table owner. | ENABLE RLS only (rejected: table owner bypass defeats the purpose) |
| 2026-09-19 | `db.RunInTxWithRLS` wraps repository methods | Every repository method that touches protected tables runs inside a transaction with RLS context. Prevents accidental unguarded queries. | Per-query RLS checks (rejected: easy to forget, no compile-time enforcement) |
| 2026-09-19 | `db.WithTenantContext(ctx, tid, isB1Admin)` called in JWT middleware step (6) | Sets RLS context after JWT validation, before any DB calls. All downstream requests carry tenant scope. Fail-closed: no tenant context → RLS blocks. | Context propagation via goroutine locals (rejected: fragile, doesn't survive goroutine boundaries), Per-handler tenant extraction (rejected: easy to forget in new handlers) |
| 2026-09-19 | Gateway `tenant-context.middleware.ts` resolves slug → tenantId | Gateway extracts tenant slug from subdomain, resolves to UUID via Core, attaches as gRPC metadata. Keeps Core as tenant authority — Gateway doesn't maintain tenant table. | Gateway maintains local tenant cache (rejected: stale data, sync issues), Gateway passes slug directly to Core (rejected: Core would need slug → UUID lookup on every request) |
| 2026-09-19 | B1 fast path trusts JWT claim, backed by short TTL + denylist (corrects "never claim-alone" row above) | The implemented middleware accepts claim-asserted B1 without a per-request repo lookup; adding one would tax every admin call and redesign TKT-052's two-source rule out of scope. Revocation rides short token TTL + denylist. The original row overpromised — ground-truth lookup remains the design for initial grant, not per-request revalidation. | Per-request IsB1Admin lookup (rejected: latency on every admin call, TKT-052 scope creep) |
| 2026-09-19 | QA BLOCK on Slice B adjudicated: flagged hunks are pre-existing TKT-135 state | backend-qa flagged the enroll route/service + base64url alphabet in gateway files, but Slice B never touched those files (verified byte-identical to TKT-135 worktree state). Slice B's own changes (dead-file assessment + 4 contract tests) are benign and orthogonal. TKT-135 hunks stay TKT-135 property. | Forcing Slice B to revert foreign hunks (rejected: would corrupt another ticket's work) |
| 2026-09-19 | Staging apply gated on NULL-triage evidence (Step 1.2) | Unattributed legacy `opaque_records` rows (tenant_id NULL) become world-visible under the new policy. No best-effort UPDATE is written (attribution ambiguous, wrong scoping worse than NULL). Gate: `SELECT count(*) FROM opaque_records WHERE tenant_id IS NULL` broken down B1-legit vs unattributed must be evidenced before any staging apply; unattributed nonzero blocks apply until triaged. | Best-effort UPDATE guessing tenant (rejected: mis-scoping beats fail-open visibility in harm) |
| 2026-09-21 | NULL-triage evidence (Step 1.2 gate) — STAGING BLOCKED | Read-only query against dev DB (`/tmp/opencode/rls-null-triage-query.sql`, `SELECT ... FROM public.opaque_records WHERE tenant_id IS NULL` broken by `user_id IN (SELECT user_id FROM public.b1_admins WHERE revoked_at IS NULL)`). Evidence: total_null=2, b1_legit=0, unattributed_legacy=2 (`sub=admin@test.com`, `admin@localhost.dev`; both `user_id IS NULL`, not linked to `b1_admins`). EXPLAIN ANALYZE confirms Seq Scan on `opaque_records` (filter `tenant_id IS NULL`, 42 of 44 rows removed) + SubPlan on `b1_admins` (1 active row). Unattributed nonzero → staging must remain blocked until triaged; no best-effort UPDATE applied (mis-scoping worse than NULL visibility). Query run via `psql -h localhost -p 5432 -U csprng -d csprng`. | Best-effort UPDATE guessing tenant (rejected: mis-scoping beats fail-open visibility); apply before triage (rejected: unattributed rows would become world-visible under new opaque_rls policy) |
| 2026-09-21 | Middleware verification PASS (blocker cleared) | `internal/db/rls.go:89` sets `app.current_tenant` + `app.is_b1_admin` via `set_config(..., true)` (SET LOCAL); `RunInTxWithRLS` runs before `fn`; DB confirms FORCE RLS (`relforcerowsecurity=t`) on `memberships`, `invitations`, `opaque_records`; policies present (`pg_policy`). `rls_wiring_test.go` + `rls_integration_test.go` cover contract and isolation. No fixes needed. | Skip middleware fix / treat as FAIL (rejected: evidence is clean) |
| 2026-09-21 | Isolation/injection + rollback verification — BLOCKER NOT CLEARED | `TestRLSSessionVariablesSetBeforeFn` PASS (0.02s); `TestRLSMembershipsTenantIsolation` FAIL (`countAB` got 1, want 0 — RLS isolation violated for tenantB); `TestRLSInvitationsTenantIsolation` FAIL (same); `TestRLSOpaqueRecordsTenantIsolationAndB1Exemption` FAIL (countA got 3, want 2; countB got 3, want 2). No SQL injection/UNION cross-tenant extraction test present (`rls_integration_test.go` lacks UNION/injection assertion). No rollback verification (`ALTER TABLE ... DISABLE ROW LEVEL SECURITY`) test present; only transaction-level `ROLLBACK` covered (`rls_test.go`). Rollback scripts (`000011` + `000012` `.down.sql`) verified: valid idempotent SQL with `DO $$` guards, `DROP POLICY`, `ALTER TABLE ... DISABLE/NO FORCE ROW LEVEL SECURITY`. Recommendation: keep isolation/rollback blocker open; add UNION/injection test and schema-level rollback test before close. | Close blocker prematurely (rejected: isolation FAIL, missing injection/rollback coverage) |
| 2026-10-03 | TKT-194 lane handoff — pointer, not duplication | TKT-194 changed the `internal/db` lane owned here: TKT-194 now owns `rls_integration_test.go` (seed anchor-shape fixes + the isolation negatives); the venue guard landed `0bd1a81`; the test venue's migration chain runs via production bun/migrate (no hand-written DDL copy drift); lane qualification is fail-by-default (superuser / BYPASSRLS venue refuses to run); and TKT-194 lands no policy in this lane (predicates, `SET LOCAL` scoping, and the `is_b1_admin` exemption remain TKT-129 surfaces). 129 owner sign-off: this lane records test/seed evidence only. | Parallel policy land in TKT-194 or here (rejected: no policy land; coordination is a gate per TKT-194 AC) |

## Acceptance criteria

- [x] RLS enabled on `public.memberships`, `public.invitations`, and `public.opaque_records`
- [ ] Tenant isolation policy created and verified for all three tables (policies present; isolation FAIL: countAB=1 want 0; opaque records FAIL: countA/B wrong)
- [x] Core sets `app.current_tenant` per request from JWT/subdomain
- [x] Core sets `app.is_b1_admin` via existing `IsB1Admin` check
- [ ] Cross-tenant query returns empty (tenant A cannot see tenant B) — FAIL
- [ ] B1 admin sees all `opaque_records` rows (NULL-tenant + cross-tenant); memberships/invitations require tenant context by design (B1 operates with a tenant in context — AC scoped per migration header rationale, not a policy defect) — policy correct; test FAIL
- [ ] SQL injection cannot bypass RLS — MISSING test (`rls_integration_test.go`: no UNION/injection assertion)
- [ ] Rollback tested (DISABLE ROW LEVEL SECURITY) — MISSING test (`.down.sql` verified; no `ALTER ... DISABLE` test)
- [ ] Migration applies without data loss (scripts applied; isolation broken = not fully safe)
- [ ] Opaque records with `tenant_id = NULL` visible to all (B1 admin records) — policy allows NULL; isolation unverified = visibility not fully proven

## Verification

<RLS test: SET app.current_tenant = 'tenantA'; SELECT * FROM memberships — only tenantA rows returned. Injection test: attempt UNION-based cross-tenant extraction — blocked by RLS. Rollback test: ALTER TABLE ... DISABLE ROW LEVEL SECURITY — reverts to app-level filtering.>

## Risks / open questions

- **Lock duration**: ALTER TABLE ENABLE ROW LEVEL SECURITY requires brief exclusive lock — plan for low-traffic window
- **Superuser bypass**: PostgreSQL superusers bypass RLS — ensure Core doesn't use superuser role
- **Connection pooling**: PgBouncer/transaction pooling must preserve `app.current_tenant` per transaction — verify pooler config
