package authz

import (
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/csprng/core/internal/policy"
)

// ErrVerticalUnresolvable refuses a vertical resolution that cannot
// produce a tenancy's requirement set: the tenancy row is missing, the
// lookup failed, the declared value is empty, or no engine was wired.
// An unresolvable tenancy is a REFUSAL, never an empty list (ADR-038
// D4 rule 2, PRESERVED by r15): an empty list is the automatic-release
// trigger, so a lookup failure mapped to empty would be an automatic
// release produced by an error.
var ErrVerticalUnresolvable = errors.New("authz: tenancy vertical is unresolvable")

// industryReader is the seam over the public.tenants row this package
// reads the tenancy's declared vertical through. It is implemented by
// the caller (the directory), never by the applicant: the declared
// vertical is the tenancy's, not a claim (ADR-038 D1/D3).
//
// METHOD SET (pinned, TKT-103d Implementation details §1): exactly
// one method —
//
//	IndustryForTenant(tenantID uuid.UUID) (string, error)
//
// It returns the tenancy's stored `industry` text verbatim. An error
// (or an empty string) means unresolvable and refuses. Implementations
// must not fall back to any other vertical source.
type industryReader interface {
	IndustryForTenant(tenantID uuid.UUID) (string, error)
}

// ResolveVerticalForTenancy resolves the marketplace tenancy's declared
// vertical server-side and fail-closed (ADR-038 D1/D4/D6a): it reads
// the tenancy's declared vertical via tenants (industryReader),
// canonicalises it with policy.ParseVertical, resolves the effective
// set through the tenancy-bound engine (policy.Engine.Resolve with
// key = policy.OverrideKey{TenantID, Vertical}), and returns a refusal
// error on an empty/unresolvable tenancy.
//
//   - the EMPTY value is INVALID: a tenancy with no declared vertical
//     has no resolved requirement list and no release;
//   - an UNMAPPABLE value (a legacy or retired label) floors to the
//     GENERIC PROOF set on the read path (D6a) — never the empty list
//     and never the licence triple. The generic-proof set is the
//     business list (business_registration, registering_authority,
//     registered_practitioner_name), which is also the catalogue
//     entry of policy.VerticalGeneral, so the fallback vertical is
//     VerticalGeneral;
//   - a recognised value resolves its own catalogue set through the
//     engine.
//
// No other package may re-read tenants.industry after this call.
func ResolveVerticalForTenancy(tenantID uuid.UUID, engine *policy.Engine, tenants industryReader) (policy.Vertical, policy.RequirementSet, error) {
	if tenantID == uuid.Nil {
		return "", policy.RequirementSet{}, fmt.Errorf("%w: nil tenancy id", ErrVerticalUnresolvable)
	}
	if engine == nil {
		return "", policy.RequirementSet{}, fmt.Errorf("%w: no policy engine wired", ErrVerticalUnresolvable)
	}
	if tenants == nil {
		return "", policy.RequirementSet{}, fmt.Errorf("%w: no tenancy reader wired", ErrVerticalUnresolvable)
	}
	industry, err := tenants.IndustryForTenant(tenantID)
	if err != nil {
		return "", policy.RequirementSet{}, fmt.Errorf("%w: %v", ErrVerticalUnresolvable, err)
	}
	v, ok := policy.ParseVertical(industry)
	if !ok {
		// Empty is INVALID (refusal). A non-empty unmappable value
		// floors to the generic-proof set (D6a read-path floor).
		if strings.TrimSpace(industry) == "" {
			return "", policy.RequirementSet{}, fmt.Errorf("%w: tenancy declares no vertical", ErrVerticalUnresolvable)
		}
		v = policy.VerticalGeneral
	}
	rs, _ := engine.Resolve(policy.OverrideKey{TenantID: tenantID, Vertical: v}, "")
	return v, rs, nil
}
