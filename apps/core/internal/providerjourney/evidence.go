// Package providerjourney — SubmitEvidence handler (TKT-293d).
//
// SubmitEvidence serves the deferred provider-journey contract 16
// (POST /providers/join/evidence, Core half): it validates the
// caller's evidence bundle against the 103d-resolved RequirementSet
// the policy engine resolves for the interceptor tenancy, advances
// the caller's verification state through the landed policy seam
// (SubmitEvidence then BeginReview), and persists only the resulting
// state fields through the TKT-103e columns. Evidence values are
// validated and discarded; no evidence value is ever written to any
// column, and the transition stops at pending_review — Approve is
// the tenant-admin review's act, never the intake's.
package providerjourney

import (
	"context"
	"errors"

	"github.com/csprng/core/internal/authz"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/csprng/core/internal/policy"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	// ErrVerificationNotInTenant is the generic miss: no membership
	// row for the subject in the caller's tenancy. It never reveals
	// which half (tenancy vs row) failed.
	ErrVerificationNotInTenant = errors.New("providerjourney: verification not in tenant")
	// ErrVerificationStoreUnavailable is the downstream-store-down
	// signal: the tenant store could not be reached.
	ErrVerificationStoreUnavailable = errors.New("providerjourney: verification store unavailable")
)

// providerRole returns the caller's provider-side role string (the
// memberships row key), or "" when the caller holds none.
func providerRole(tc *authz.TenantContext) string {
	for _, role := range tc.Roles {
		if role.IsProviderSide() {
			return string(role)
		}
	}
	return ""
}

// SubmitEvidence validates the evidence bundle and advances the
// caller's verification state to pending_review. Status mapping
// (ticket §4): OK + membership_id on success; NOT_FOUND for no
// tenancy or no membership row; INVALID_ARGUMENT for an invalid
// bundle; FAILED_PRECONDITION for an illegal transition (state
// unchanged, zero writes); UNAVAILABLE for a nil dep or a down
// store; INTERNAL otherwise.
func (s *Service) SubmitEvidence(ctx context.Context, req *providerv1.SubmitEvidenceRequest) (*providerv1.SubmitEvidenceResponse, error) {
	// Tenancy first: no interceptor tenancy is the generic
	// NOT_FOUND miss (§4), never the interceptor's unauthenticated
	// oracle.
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" {
		return nil, status.Error(codes.NotFound, "not found")
	}
	// TKT-293j §5 ruling (ii): the provider-row binding leg is NOT
	// required on this RPC. The caller may be the gateway's service
	// identity (no provider row binds the service sub), so
	// resolving the subject would deny every service call before
	// evidence validation — the live domain `400` 293h's bar needs
	// would be unreachable. Tenancy + provider-side role still gate
	// (see authorizeSubmitEvidence); the provider-row lookup the
	// other RPCs keep is skipped here only. No oracle is introduced:
	// downstream misses stay the generic NOT_FOUND through the same
	// Verification seam (see the decision-log oracle analysis).
	p, err := s.authorizeSubmitEvidence(ctx)
	if err != nil {
		return nil, err
	}
	// Nil deps fail closed (UNAVAILABLE), never as a miss.
	if s.deps.Verification == nil || s.deps.Engine == nil || s.deps.OpenTenant == nil {
		return nil, status.Error(codes.Unavailable, "evidence intake unavailable")
	}
	role := providerRole(p.tc)
	if role == "" {
		return nil, status.Error(codes.NotFound, "not found")
	}

	// Resolve the requirement list from the tenancy-bound engine
	// before any evidence validation. The server-selected vertical
	// is the platform default; no applicant-declared vertical or
	// industry is ever read. The landed Resolve's bool is the
	// override HIT signal (precedence.go resolveLocked): false still
	// carries a fully resolved set (selected/default/catalogue), so
	// the set is consumed either way — but an empty requirement list
	// is never accepted here, because the empty list is the
	// automatic-release trigger and this transport must not fire it.
	tenantID, _ := uuid.Parse(p.tc.TenantID)
	set, _ := s.deps.Engine.Resolve(policy.OverrideKey{TenantID: tenantID, Vertical: policy.DefaultVertical}, "")
	if len(set.Requirements) == 0 {
		return nil, status.Error(codes.InvalidArgument, "no requirement list in force")
	}
	if err := validateEvidence(req.GetEvidence(), set.Requirements); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	// Open the tenant-scoped handle for the interceptor-resolved
	// tenancy; it is closed after the call and is the only handle
	// the writer ever sees.
	handle, err := s.deps.OpenTenant(p.tc.TenantID)
	if err != nil || handle == nil {
		return nil, status.Error(codes.Unavailable, "verification store unavailable")
	}
	defer func() { _ = handle.Close() }()

	state, membershipID, err := s.deps.Verification.LoadVerification(ctx, handle, p.tc.UserID, role)
	if err != nil {
		return nil, mapVerificationErr(err)
	}

	// Advance through the landed seam: SubmitEvidence then
	// BeginReview, persisting each state the seam produces. An
	// illegal transition returns the state unchanged with zero
	// writes.
	attested, err := policy.SubmitEvidence(state)
	if err != nil {
		return nil, mapVerificationErr(err)
	}
	if err := s.deps.Verification.SaveVerification(ctx, handle, p.tc.UserID, role, attested); err != nil {
		return nil, mapVerificationErr(err)
	}
	review, err := policy.BeginReview(attested)
	if err != nil {
		return nil, mapVerificationErr(err)
	}
	if err := s.deps.Verification.SaveVerification(ctx, handle, p.tc.UserID, role, review); err != nil {
		return nil, mapVerificationErr(err)
	}
	return &providerv1.SubmitEvidenceResponse{MembershipId: membershipID}, nil
}

// validateEvidence rejects unknown keys, missing required keys, and
// empty values. The bundle is validated and then discarded — nothing
// here is stored.
func validateEvidence(evidence map[string]string, requirements []policy.EvidenceRequirement) error {
	required := make(map[string]struct{}, len(requirements))
	for _, r := range requirements {
		required[r.Key] = struct{}{}
	}
	for key, value := range evidence {
		if _, ok := required[key]; !ok {
			return errors.New("unknown evidence key")
		}
		if value == "" {
			return errors.New("empty evidence value")
		}
	}
	for key := range required {
		if _, ok := evidence[key]; !ok {
			return errors.New("missing required evidence key")
		}
	}
	return nil
}

// authorizeSubmitEvidence is SubmitEvidence's provider leg
// (TKT-293j §5 ruling (ii)): identical tenancy + provider-role
// checks to authorize(), but WITHOUT the Subject.ResolveProviderBySubject
// binding. The service-identity caller has no provider row, and the
// evidence seam below keys state on (tenant, subject, role) through
// the Verification writer — an unresolvable subject therefore reads
// as the same generic NOT_FOUND miss authorize() would have produced
// via ErrProviderNotFound, with no new distinguishable error (see the
// ticket's decision log for the full oracle analysis). Every other
// RPC keeps the landed authorize() rule unchanged.
func (s *Service) authorizeSubmitEvidence(ctx context.Context) (*principal, error) {
	tc, ok := authz.TenantContextFrom(ctx)
	if !ok || tc == nil || tc.TenantID == "" {
		return nil, status.Error(codes.Unauthenticated, "unauthenticated")
	}
	providerLeg := false
	for _, role := range tc.Roles {
		if role.IsProviderSide() {
			providerLeg = true
			break
		}
	}
	if !providerLeg {
		return nil, status.Error(codes.PermissionDenied, "provider role required")
	}
	return &principal{tc: tc}, nil
}

// mapVerificationErr maps the verification seam's errors to the §4
// status table.
func mapVerificationErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrVerificationNotInTenant):
		return status.Error(codes.NotFound, "not found")
	case errors.Is(err, policy.ErrIllegalTransition):
		return status.Error(codes.FailedPrecondition, "illegal verification transition")
	case errors.Is(err, ErrVerificationStoreUnavailable):
		return status.Error(codes.Unavailable, "verification store unavailable")
	default:
		return status.Error(codes.Internal, "internal error")
	}
}
