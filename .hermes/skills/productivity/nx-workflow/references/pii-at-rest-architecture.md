# PII-at-Rest Architecture Decisions

Source: TKT-127 (email blinding + L3 encryption), TKT-129 (RLS enforcement), TKT-124 (L2 TRK lifecycle), TKT-125 (L1 CRK + booking PII).

## Two-Tier Encryption Model

| Layer                                               | Key holder    | Server can read? | Use case         |
| --------------------------------------------------- | ------------- | ---------------- | ---------------- |
| `public.users.email` encrypted with L3 platform key | Platform (L3) | Yes (for SMTP)   | Auth, comms, ops |
| `tenant.consumers` PII encrypted with L1 client key | Consumer (L1) | No               | True privacy     |

## Blind Index Construction

- `email_lookup = HMAC-SHA256(email, pepper)` computed via OpenBao Transit
- Transit mount: `/pii/hmac/pii-blind-index` (platform-level, not tenant-scoped)
- Rationale: login lookup happens before tenant context is known
- Pepper material never leaves Transit — server sends email, receives HMAC tag

## OPAQUE Records Multi-Tenancy

- `opaque_records.sub = HMAC(email:tenant_id)` for tenant users
- `opaque_records.sub = HMAC(email)` for B1 admins (NULL tenant_id)
- Each tenant gets isolated OPAQUE state
- Login context (tenant page vs admin page) determines which HMAC to compute

## Row-Level Security (RLS)

- `public.memberships`, `public.invitations`, `opaque_records` enforce RLS
- `app.current_tenant` session variable set in JWT middleware after auth
- `app.is_b1_admin` set via existing `IsB1Admin` function (queries b1_admins table, not JWT claim)
- FORCE RLS applied to prevent table owner bypass
- `db.RunInTxWithRLS` wraps all repository methods touching protected tables
- B1 admins get cross-tenant visibility; regular users see only their tenant

## Session Variable Flow

1. JWT validated → extract user_id + tenant_id
2. `IsB1Admin(user_id)` queries b1_admins table (ground truth, not JWT)
3. `db.WithTenantContext(ctx, tenant_id, isB1Admin)` sets session vars
4. All downstream DB calls via `db.RunInTxWithRLS` inherit the context

## OPAQUE Login Path (No JWT)

The OPAQUE login flow presents a chicken-and-egg problem: Signal calls Core's `GetRecord` RPC (sub-only, no JWT) to fetch the record for PAKE proof verification, but Core's `GetRecord` requires a tenant context that only exists after a JWT is minted (which happens after login succeeds).

**Dev-only resolution:** A gRPC auth interceptor on `OpaqueRecordService` resolves `CSPRNG_DEFAULT_APP_SLUG` → tenant_id and attaches `db.WithTenantContext` to the request context. This is a no-op when the env var is unset (production). Implemented in `tenant_interceptor.go` — wired via `grpc.ChainUnaryInterceptor` alongside the recovery interceptor.

**Production resolution:** The tenant must come from the JWT (post-login) or from request metadata. The OPAQUE login path is the only flow that needs the dev shortcut — all other paths have a JWT by the time they reach Core.

## Enrollment Error Diagnosis

The `enrollment putrecord: not enrolled` log at `enrollment_wiring.go:395` fires when `authz.Enroll()` returns `ErrEnrollmentUnavailable`. The `enrollOutcomeName()` function collapses all `ErrEnrollmentUnavailable` errors to `outcome: "unavailable"`, losing the underlying cause. The log line should include `zap.Error(err)` to preserve the specific error.

**Possible causes (ranked by likelihood on the OPAQUE path):**

1. **Blind index HMAC failure** (`enrollment.go:837`) — `deps.BlindIndex.BlindIndexEmailLookup(ctx, email)` fails. Transit was reachable at startup (so `BlindIndex` is non-nil), but the call fails mid-request (OpenBao down, mount deleted, token expired, network issue).
2. **User directory lacks email_lookup fill** (`enrollment.go:965`) — the user exists but their `email_lookup` column is NULL. This happens if the user was created before dual-write was enabled, or the backfill hasn't run yet.
3. **ResolveTenant DB error** (`enrollment.go:868`) — the `selectActiveTenantBySlugSQL` query fails (connection timeout, etc.). Note: if the tenant is unknown or inactive, it returns `ErrEnrollmentDenied` (outcome `"denied"`), not `"unavailable"`.
4. **Missing enrollment stores** (`enrollment.go:808`) — `deps.Users/Members/Records` is nil. But the constructor checks this, so it shouldn't fire if the wiring is active.
5. **Missing tenant directory** (`enrollment.go:861`) — `deps.Tenants` is nil. Same constructor guard.
6. **Missing invite directory** (`enrollment.go:904`) — `deps.Invites` is nil. Constructor sets `NewInMemoryInviteDirectory()`, so shouldn't be nil.
7. **Status hook error** (`enrollment.go:936`) — `ActiveMembershipHook` failed.

**Debugging rule:** When you see `outcome: "unavailable"` in enrollment logs, the underlying error is lost. Add `zap.Error(err)` to the log line at `enrollment_wiring.go:395` before investigating further. Without it, you're guessing which of the 7 paths fired.

## Backup/Recovery

- `ciphertext_lt` (long-term consumer PII) kept for backup
- Consumer CRK is account-scoped (not device-scoped) — same across devices
- Recovery = restore CRK from auth → all PII decryptable on any device
- Booking ephemeral keys are per-booking — lost if device lost (acceptable, short-lived)

## Audit Trail

- Audit is a side-effect of viewing (not a gating mechanism)
- Local log + async server sync
- Compliance evidence without blocking UX
