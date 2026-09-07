package authz

import (
	"context"
	"errors"
	"fmt"
)

// TenantContext is the per-request authorization surface carried via
// context.Context. It is the source of truth that downstream service
// handlers consult (via TenantContextFrom + RequireRole) before
// touching tenant-scoped resources. The struct intentionally does
// NOT carry the connection or the schema name — that lives in the
// internal/db.SearchPathSetter (apps/core/internal/db) and is plumbed
// by the server layer. Splitting the two keeps this package free of
// any database/sql or Bun dependency.
type TenantContext struct {
	// UserID is the stable opaque subject from the validated claims
	// (auth.md §1 "Stable opaque sub"). It is the actor identity for
	// audit and for ABAC checks (own-resource checks, etc.).
	UserID string

	// TenantID is the opaque tenant id from the validated claims
	// (rbac-rls.md §2.3). It is empty for B1-platform operations
	// (the Claims validator permits this only when every role is a
	// B1-platform role).
	TenantID string

	// Roles is the typed slice of roles the caller holds for the
	// current tenant. Independent providers carry RoleIndependent
	// and live in `ind_{provider_id}`; org-based users carry one
	// of the B2 / C org roles per §2.2.
	Roles []Role

	// RequestID is the request correlation id used in structured
	// logs and traces. It is optional — empty string is allowed —
	// but production code populates it from the gateway's request
	// id header (e.g. X-Request-Id) so deny decisions can be
	// correlated end-to-end.
	RequestID string
}

// ErrNoTenantContext is returned by RequireRole when the request
// context does not carry a TenantContext. This is a denial, not an
// internal error: middleware/handler code that forgot to inject the
// tenant context is a bug, but a missing context from an external
// caller is a security signal and we deny.
var ErrNoTenantContext = errors.New("authz: no tenant context in request")

// ErrRoleDenied is returned by RequireRole when the role check fails.
// The typed error carries no claim details so it can be safely
// logged at the boundary without leaking PII; callers that need to
// distinguish reasons inspect errors.Is or fmt.Unwrap.
var ErrRoleDenied = errors.New("authz: role denied")

// errRoleDeniedf builds a wrapped ErrRoleDenied with the missing-
// role name as part of the message; the wrapping is for log-only
// context, not for errors.As — callers must treat any
// errors.Is(err, ErrRoleDenied) as the canonical signal.
func errRoleDeniedf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRoleDenied, fmt.Sprintf(format, args...))
}

type ctxKey struct{}

// WithTenantContext returns a copy of ctx carrying tc. The middleware
// that extracts and validates the JWT claims calls this exactly once
// per request, downstream of ValidateClaims and before the handler
// runs.
//
// A nil tc is a no-op (returns the original ctx) so caller code can
// write `WithTenantContext(ctx, maybeExtractTC(r))` without a nil
// guard.
func WithTenantContext(ctx context.Context, tc *TenantContext) context.Context {
	if tc == nil {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, tc)
}

// TenantContextFrom returns the TenantContext stored on ctx and true
// when present, or (nil, false) when absent. Handlers that genuinely
// require a tenant context should call RequireRole which produces a
// typed denial; handlers that need to inspect the context optionally
// should use this helper.
func TenantContextFrom(ctx context.Context) (*TenantContext, bool) {
	tc, ok := ctx.Value(ctxKey{}).(*TenantContext)
	if !ok || tc == nil {
		return nil, false
	}
	return tc, true
}

// RequireRole enforces that the request context carries a tenant
// context whose Roles contain the requested role.
//
// B1-platform roles (RoleB1PlatformAdmin today; future B1-platform
// roles would slot in via IsB1Platform) are accepted without a
// tenant_id — they operate on the public schema per §2.4. Every
// other role requires the request to carry a TenantContext with
// that role in its Roles slice.
//
// Deny-by-default is recorded in the TKT-052 Decision log: an
// unknown role (not in the matrix) produces a typed deny, and a
// missing TenantContext produces a typed deny via ErrNoTenantContext.
//
// This helper does NOT consult the (role, action) permission matrix;
// it is the precondition for downstream action checks. Callers
// combine it with Permission for full authorization:
//
//	if err := authz.RequireRole(ctx, authz.RoleOrgAdmin); err != nil { return err }
//	ok, reason := authz.Permission(authz.RoleOrgAdmin, authz.ActBookingsWrite)
//
// Splitting the two keeps RequireRole allocation-free for the
// common case (one map lookup) and lets application code add fine-
// grained ABAC checks (time-bound, resource-ownership, etc.) per
// rbac-rls.md §2.5 without bloating the helper.
func RequireRole(ctx context.Context, role Role) error {
	if !role.IsValid() {
		return errRoleDeniedf("requested role %q is not in matrix", string(role))
	}

	tc, ok := TenantContextFrom(ctx)
	if !ok {
		return ErrNoTenantContext
	}

	// B1-platform roles are accepted regardless of TenantID — they
	// are the §2.4 cross-tenant escape hatch for ops.
	if role.IsB1Platform() {
		for _, r := range tc.Roles {
			if r == role {
				return nil
			}
		}
		return errRoleDeniedf("B1-platform role %q missing from claims", string(role))
	}

	// Non-B1 roles require both a tenant_id and the role present
	// in the tenant context's roles.
	if tc.TenantID == "" {
		return errRoleDeniedf("non-B1 role %q requires tenant_id", string(role))
	}
	for _, r := range tc.Roles {
		if r == role {
			return nil
		}
	}
	return errRoleDeniedf("role %q not in tenant context roles", string(role))
}
