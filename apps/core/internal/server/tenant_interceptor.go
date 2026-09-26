package server

import (
	"context"
	"strings"

	"github.com/csprng/core/internal/authz"
	"github.com/csprng/core/internal/config"
	"github.com/csprng/core/internal/db"
	"go.uber.org/zap"
	"google.golang.org/grpc"
)

// NewTenantContextInterceptor returns a gRPC unary server interceptor
// that resolves CSPRNG_DEFAULT_APP_SLUG to a tenant_id and attaches
// db.WithTenantContext to the request context. This is the dev-only
// RLS tenant resolution for the OPAQUE login path (Signal → Core
// GetRecord RPC), where no JWT middleware is present.
//
// The interceptor is a no-op when:
//   - CSPRNG_DEFAULT_APP_SLUG is unset (production)
//   - The tenant directory is nil (DB unavailable)
//   - Slug resolution fails (misconfiguration — handler fails closed)
func NewTenantContextInterceptor(tenantDir authz.TenantDirectory) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		slug := strings.TrimSpace(config.GetEnv("CSPRNG_DEFAULT_APP_SLUG", ""))
		if slug == "" {
			return handler(ctx, req)
		}
		if tenantDir == nil {
			authLogWarn("tenant interceptor: CSPRNG_DEFAULT_APP_SLUG set but tenant directory unavailable",
				zap.String("slug", slug))
			return handler(ctx, req)
		}
		// TKT-141 F3: the row (id + the schema it claims) comes back
		// together; this interceptor needs only the id. The schema half
		// exists for ResolveTenantChannel's cross-check, not for callers
		// that never address a schema.
		row, err := tenantDir.ResolveTenant(ctx, slug)
		if err != nil {
			authLogWarn("tenant interceptor: failed to resolve CSPRNG_DEFAULT_APP_SLUG",
				zap.String("slug", slug),
				zap.Error(err))
			return handler(ctx, req)
		}
		ctx = db.WithTenantContext(ctx, row.ID, false)
		return handler(ctx, req)
	}
}
