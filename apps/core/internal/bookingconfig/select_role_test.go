package bookingconfig

import (
	"testing"

	"github.com/csprng/core/internal/authz"
)

func TestSelectRoleSelectsSingleRole(t *testing.T) {
	cases := []struct {
		roles []authz.Role
		want  Role
	}{
		{[]authz.Role{authz.RoleConsumer}, RoleConsumer},
		{[]authz.Role{authz.RoleProvider}, RoleProvider},
		{[]authz.Role{authz.RoleOrgAdmin}, RoleOrgAdmin},
		{[]authz.Role{authz.RoleB1PlatformAdmin}, RolePlatformAdmin},
		{[]authz.Role{authz.RoleIndependent}, RoleProvider},
		// non-bookable roles ignored
		{[]authz.Role{authz.RoleConsumer, authz.Role("b2.org_member")}, RoleConsumer},
	}
	for _, c := range cases {
		got, ok := SelectRole(c.roles)
		if !ok || got != c.want {
			t.Errorf("SelectRole(%v) = (%q, %v), want (%q, true)", c.roles, got, ok, c.want)
		}
	}
}

func TestSelectRoleRefusesMultiRole(t *testing.T) {
	cases := [][]authz.Role{
		{authz.RoleConsumer, authz.RoleProvider},
		{authz.RoleConsumer, authz.RoleOrgAdmin},
		{authz.RoleB1PlatformAdmin, authz.RoleConsumer},
		{authz.RoleProvider, authz.RoleOrgAdmin, authz.RoleConsumer},
		{}, // empty
		{authz.Role("b2.org_member"), authz.Role("b2.org_viewer")}, // no bookable roles
	}
	for _, roles := range cases {
		got, ok := SelectRole(roles)
		if ok || got != "" {
			t.Errorf("SelectRole(%v) = (%q, %v), want (\"\", false)", roles, got, ok)
		}
	}
}
