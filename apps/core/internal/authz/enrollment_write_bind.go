package authz

import (
	"github.com/google/uuid"
)

// bindEnrollmentUserID binds the tenant-local user id for a NEW C-side
// enrollment (TKT-347a). It lives OUTSIDE enrollment.go on purpose:
// enrollment.go carries zero DeriveAutoReleaseUserID( occurrences so
// TKT-396's signed-capability authority stays single-sourced there, and
// zero DeriveTenantUserID( occurrences once the ceremony routes through
// this seam.
//
// A plain consumer (no capability token) binds the same sha-derived id
// the auto-release wrote for (tenant, blind tag), so `users`, `ident`,
// memberships and the party row converge on ONE id. blindTag is the
// already-normalized tag Enroll computed — never plaintext email, never
// a re-implemented indexer and never a second derivation discipline
// (tenant_provider_identity.go:39-41 is the single source).
//
// Fail-closed / no third identity class: an empty tag never produces a
// sha id. A live indexer returning an empty tag is already refused in
// Enroll with ErrEnrollmentUnavailable; a nil indexer (legacy) leaves
// blindTag empty and keeps the known v5 (anchor, channel) class via
// DeriveTenantUserID. The signed-capability path is untouched: when a
// capability is adopted, Enroll overrides this binding with cap.UserID
// and writes only the ident row.
func bindEnrollmentUserID(uid uuid.UUID, ch TenantChannel, blindTag string) (uuid.UUID, error) {
	if blindTag != "" {
		return DeriveAutoReleaseUserID(ch.TenantID.String(), blindTag), nil
	}
	return DeriveTenantUserID(uid, ch)
}
