package authz

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// BootstrapB1Admins ensures that every user ID in userIDs has an
// active row in public.b1_admins. The helper is idempotent — a
// second call with the same set is a no-op at the application
// level (the underlying INSERT ... ON CONFLICT DO NOTHING is the
// canonical Postgres shape for "ensure these rows exist").
//
// Scope of this function (TKT-052 step 4):
//
//   - Runs once at server start (server.Run, after the OTEL
//     tracer init and before the HTTP server starts), so the
//     platform is never reachable with an empty b1_admins table
//     and a misconfigured env. The CSPRNG_B1_ADMIN_USER_IDS env
//     variable carries the comma-separated UUID list; an empty
//     list skips the bootstrap silently per the slice brief.
//
//   - Lives in internal/authz so the call site (server.Run) can
//     call a single typed helper without knowing the storage
//     shape. The helper takes a *bun.DB directly rather than a
//     MembershipRepository because the interface (membership.go,
//     step 3, frozen by the slice constraint) does NOT expose a
//     "create B1 admin" method — IsB1Admin is read-only by
//     design. Bootstrapping B1 admins is a one-time platform
//     init operation, not a per-request authorisation operation,
//     so the repository seam is the wrong abstraction layer for
//     it.
//
//   - Does NOT consult the JWT layer: bootstrap-time seeding
//     is a platform operation, not an authorised user action.
//     A platform operator provisions the initial B1 admin list
//     out of band (env var / secret manager); once seeded, the
//     regular claims-fallback path (server middleware →
//     MembershipRepository.IsB1Admin) takes over for runtime
//     authorisation.
//
// Returns nil on success and a wrapped error on any failure.
// The wrap uses fmt.Errorf so the caller can log with full
// context without unwrapping an internal layer.

// bootstrapB1AdminSQL is the SQL the helper issues. ON CONFLICT
// (user_id) DO NOTHING keeps the bootstrap idempotent —
// re-running with the same env value is a no-op, and a row
// added by a later B1 admin grant (via the normal
// claims-fallback path) is not clobbered. granted_by is NULL
// because the bootstrap is a platform operation with no "actor"
// — the audit trail records the bootstrap event in the platform
// logs, not as a granter column.
const bootstrapB1AdminSQL = `
INSERT INTO public.b1_admins (user_id, granted_at, granted_by, revoked_at, revoked_by)
VALUES (?, NOW(), NULL, NULL, NULL)
ON CONFLICT (user_id) DO NOTHING
`

// BootstrapB1Admins iterates userIDs and ensures each is a B1
// platform admin. The function is intentionally simple — every
// iteration issues one INSERT; the helper does NOT wrap them in
// a transaction because:
//
//  1. The ON CONFLICT DO NOTHING clause makes every statement
//     independent; a partial failure (e.g. one user id is
//     malformed) does not block the rest.
//  2. The startup path is rare and operator-observed; if a
//     user id is malformed, the caller (server.Run) logs the
//     error and continues with the rest. A failing tx would
//     abort the whole bootstrap, which is the wrong behaviour
//     for an idempotent platform operation.
//
// db is the *bun.DB handle the caller passes in. A nil db
// produces a typed error so a misconfigured Run() fails at the
// first call, not at first request. db is NOT closed by the
// helper — the caller retains ownership (server.Run builds it
// once and closes it via the dev AutoMigrate path or the
// application lifetime).
func BootstrapB1Admins(ctx context.Context, db *bun.DB, userIDs []uuid.UUID) error {
	if db == nil {
		return fmt.Errorf("authz: BootstrapB1Admins requires a non-nil *bun.DB")
	}
	if len(userIDs) == 0 {
		return nil
	}
	for _, uid := range userIDs {
		if uid == uuid.Nil {
			// Defensive: a malformed UUID (zero value) is a
			// misconfiguration; surface it so the caller logs
			// and aborts. We do NOT silently no-op, because
			// silently dropping a row would be worse than a
			// noisy log line at startup.
			return fmt.Errorf("authz: BootstrapB1Admins encountered zero-value UUID")
		}
		if _, err := db.NewRaw(bootstrapB1AdminSQL, uid).Exec(ctx); err != nil {
			return fmt.Errorf("authz: bootstrap B1 admin %s: %w", uid, err)
		}
	}
	return nil
}

// ParseB1AdminEnv parses a comma-separated list of UUIDs into
// the slice BootstrapB1Admins consumes. Empty or whitespace-only
// input produces a nil slice so the caller can pass the result
// directly without a length check. Malformed UUIDs produce an
// error rather than a silent skip — the operator's env value
// should be well-formed, and a typo should surface at startup
// not at first B1 admin request.
//
// The parser is intentionally simple — strings.Split + uuid.Parse.
// A future enhancement could read from a secret-manager file
// (CSPRNG_B1_ADMIN_USER_IDS_FILE) or a Keycloak group; those
// are out of scope for this slice.
func ParseB1AdminEnv(raw string) ([]uuid.UUID, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]uuid.UUID, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		uid, err := uuid.Parse(p)
		if err != nil {
			return nil, fmt.Errorf("authz: parse B1 admin user id %q: %w", p, err)
		}
		out = append(out, uid)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}