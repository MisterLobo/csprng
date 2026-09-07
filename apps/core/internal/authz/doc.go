// Package authz implements Phase 1 RBAC enforcement for csprng/core.
//
// # Scope of this package
//
// This package owns three contracts required by TKT-052 (RBAC + RLS) for the
// models-independent slice that unblocks TKT-049 (tenant journey) and other
// consumers:
//
//   1. A typed role/permission matrix derived from
//      docs/architecture/rbac-rls.md §2.1–§2.2: the seven roles defined by
//      the architecture are enumerated as Role values, and every (role,
//      action) tuple is resolved via Permission to an allow/deny decision
//      with a human-readable reason. The matrix is the source of truth —
//      application code MUST consult Permission rather than re-implement
//      role checks inline.
//
//   2. The Phase 1 JWT claim shape from docs/architecture/auth.md OPAQUE-
//      first profile: a Claims struct that mirrors the core-minted
//      envelope (sub, tenant_id, roles, aud, iss, exp, iat, kid) plus a
//      ValidateClaims helper that enforces expiry, signature, audience,
//      and the §2.3 contract that tenant_id is required for any non
//      B1-platform operation. The validator accepts HS256 in Phase 1
//      and is structured so that RS256 + kid rotation can be slotted in
//      without changing the public surface (see docs §7 row 1, Phase 2
//      Keycloak migration).
//
//   3. A request-scoped TenantContext type carried via context.Context
//      (WithTenantContext / TenantContextFrom) plus a RequireRole helper
//      that returns a typed error on denial. The B1-platform role is the
//      only role allowed without tenant context; every other role
//      requires a tenant-scoped context whose Roles list contains the
//      requested role.
//
// # Boundary
//
// This package does NOT depend on database/sql, Bun, pgx, or any
// transport-layer code. It is safe to import from any layer (server,
// models, CLI) and from tests that need to fake the boundary.
//
// # Deny by default
//
// Any (role, action) tuple not represented in the matrix resolves to
// deny. Any claim that fails validation (expired, tampered, missing
// required field, wrong audience, etc.) is denied. A missing tenant
// context is denied for any non-B1 role. These rules are recorded in
// the Decision log of TKT-052-rbac-rls-implementation.md.
package authz
