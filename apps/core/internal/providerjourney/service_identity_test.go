package providerjourney

import (
	"context"
	"testing"

	"github.com/csprng/core/internal/authz"
	providerv1 "github.com/csprng/core/internal/grpc/pb/csprng/provider/v1"
	"github.com/csprng/core/internal/policy"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TKT-293j AC4/AC5 — the SubmitEvidence service-identity authorize
// ruling (§5 option (ii)): the service credential (tenant + provider
// role, NO provider row bound to the sub) passes the authorize leg,
// so evidence validation runs; a mis-match (no provider role, no
// tenancy, unresolvable subject) reads as the generic denial with no
// handler writes and no oracle.

// serviceCtx builds the context the 293g interceptor attaches for a
// service-identity JWT: tenancy + provider-side role from validated
// claims, NO provider-row binding (ruling (ii)).
func serviceCtx(tenant, subj string) context.Context {
	return ctxFor(tenant, subj, authz.RoleProvider)
}

// AC4: the service credential clears the authorize() provider leg.
// Proof the handler was invoked: an INVALID bundle yields
// InvalidArgument (validation ran). Proof no row binding is
// required: the subject resolves to no provider row and the call
// still reaches validation.
func TestSubmitEvidenceServiceIdentityAuthorize(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	// No verification state for the service subject: without the
	// ruling-(ii) leg this call would deny at authorize() before any
	// validation; with it, validation runs first.
	v.states[verKey(tenantA, subject, "c.provider")] = policy.VerificationState{Status: policy.VerificationRegistered}
	s := evidenceSvc(f, v)

	// "service-subject" deliberately has NO provider row in the fake
	// (seededFake binds only `subject`).
	_, err := s.SubmitEvidence(serviceCtx(tenantA, "service-subject"), &providerv1.SubmitEvidenceRequest{
		Evidence: map[string]string{"bogus_key": "x"},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("service-identity SubmitEvidence (invalid bundle) code = %v, want InvalidArgument (authorize passed, validation ran)", status.Code(err))
	}
	if len(v.saved) != 0 {
		t.Errorf("saved %d states on invalid bundle, want zero writes", len(v.saved))
	}

	// And with a VALID bundle the only remaining denial is the
	// generic miss (no verification state for the service subject) —
	// the same NotFound a bound-but-stateless caller gets, so row
	// existence is not separately signaled.
	_, err = s.SubmitEvidence(serviceCtx(tenantA, "service-subject"), &providerv1.SubmitEvidenceRequest{Evidence: validBundle()})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("service-identity SubmitEvidence (valid bundle) code = %v, want NotFound (generic miss)", status.Code(err))
	}
	if len(v.saved) != 0 {
		t.Errorf("saved %d states on unresolvable subject, want zero writes", len(v.saved))
	}
}

// AC5: an identity mis-match fails closed without an oracle.
// (a) No provider-side role → PermissionDenied before any load.
// (b) No tenancy → NotFound, indistinguishable from (c).
// (c) Unresolvable subject + valid bundle → NotFound with the SAME
// message as (b), handler persistence never invoked (no saves).
// Wrong-issuer/unlisted/expired JWTs deny at the 293g interceptor
// (Unauthenticated, handler never invoked — covered by
// TestSubmitEvidenceNoIdentityStillFailsClosed and the service-
// identity exemption tests in internal/server); this package pins
// the handler-level half: every mis-match reaches one of these two
// generic denials and writes nothing.
func TestSubmitEvidenceServiceIdentityMismatchDenied(t *testing.T) {
	f := seededFake()
	v := newFakeVerification()
	v.states[verKey(tenantA, subject, "c.provider")] = policy.VerificationState{Status: policy.VerificationRegistered}
	s := evidenceSvc(f, v)

	// (b) No tenancy → generic miss.
	_, errNoTenancy := s.SubmitEvidence(context.Background(), &providerv1.SubmitEvidenceRequest{Evidence: validBundle()})
	if status.Code(errNoTenancy) != codes.NotFound {
		t.Fatalf("no-tenancy code = %v, want NotFound", status.Code(errNoTenancy))
	}
	// (c) Unresolvable subject → identical generic miss.
	_, errUnknown := s.SubmitEvidence(serviceCtx(tenantA, "unknown-subject"), &providerv1.SubmitEvidenceRequest{Evidence: validBundle()})
	if status.Code(errUnknown) != codes.NotFound {
		t.Fatalf("unknown-subject code = %v, want NotFound", status.Code(errUnknown))
	}
	if status.Convert(errNoTenancy).Message() != status.Convert(errUnknown).Message() {
		t.Errorf("no-tenancy message %q != unknown-subject message %q (oracle: the two must be indistinguishable)",
			status.Convert(errNoTenancy).Message(), status.Convert(errUnknown).Message())
	}
	// (a) Non-provider role → denied before any verification load.
	_, errRole := s.SubmitEvidence(ctxFor(tenantA, subject, authz.RoleConsumer), &providerv1.SubmitEvidenceRequest{Evidence: validBundle()})
	if status.Code(errRole) != codes.PermissionDenied {
		t.Fatalf("consumer-role code = %v, want PermissionDenied", status.Code(errRole))
	}
	// Handler persistence never invoked on any mis-match. Case (c)
	// DOES reach the Verification seam (validation ran; the seam's
	// miss is the generic denial), so loads==1 is expected there —
	// but no state is ever saved, on any case.
	if v.loads != 1 {
		t.Errorf("loads = %d, want 1 (only the unresolvable-subject case reaches the seam)", v.loads)
	}
	if len(v.saved) != 0 {
		t.Errorf("saved %d states, want zero writes on mis-match", len(v.saved))
	}
	if got := v.states[verKey(tenantA, subject, "c.provider")].Status; got != policy.VerificationRegistered {
		t.Errorf("state = %q, want unchanged registered", got)
	}
}
