package bookingconfig

import (
	"github.com/csprng/core/internal/authz"
)

// SelectRole implements ADR-039 D31a: a claim carrying more than one
// bookable role is refused (returns false), not resolved by precedence.
// A claim carrying exactly one bookable role resolves to that role.
// The platform-admin role is selected only when it is the only bookable
// role in the set. Non-bookable authz roles are ignored.
//
// Bookable roles are the four the booking domain recognizes: consumer,
// provider, org-admin, platform-admin. authz.RoleIndependent maps to
// RoleProvider (per RoleFromAuthz).
func SelectRole(roles []authz.Role) (Role, bool) {
	var selected Role
	count := 0
	for _, r := range roles {
		bc, ok := RoleFromAuthz(r)
		if !ok {
			continue
		}
		if !bc.IsValid() {
			continue
		}
		count++
		selected = bc
		if count > 1 {
			return "", false
		}
	}
	if count != 1 {
		return "", false
	}
	return selected, true
}
