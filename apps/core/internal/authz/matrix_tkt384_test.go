package authz

// TKT-384 — two new actions let the capability matrix discriminate the
// two /complete legs. The allow-list stays closed and deny-by-default.

import "testing"

func TestTKT384ActionsRegistered(t *testing.T) {
	if ActTenantProvision != Action("tenant.provision") {
		t.Errorf("ActTenantProvision = %q, want tenant.provision", ActTenantProvision)
	}
	if ActJourneyComplete != Action("tenant.journey.complete") {
		t.Errorf("ActJourneyComplete = %q, want tenant.journey.complete", ActJourneyComplete)
	}
	seen := map[Action]bool{}
	for _, a := range AllActions() {
		seen[a] = true
		if !a.IsValid() {
			t.Errorf("action %q from AllActions reports invalid", a)
		}
	}
	for _, a := range []Action{ActTenantProvision, ActJourneyComplete} {
		if !seen[a] {
			t.Errorf("action %q missing from AllActions", a)
		}
	}
}

func TestTKT384TenantProvisionTuples(t *testing.T) {
	type row struct {
		role    Role
		allowed bool
	}
	rows := []row{
		{RoleB1PlatformAdmin, true},
		{RoleOrgAdmin, false},
		{RoleOrgMember, false},
		{RoleOrgViewer, false},
		{RoleProvider, false},
		{RoleConsumer, false},
		{RoleIndependent, false},
		{Role("bogus"), false},
		{Role(""), false},
	}
	for _, r := range rows {
		ok, reason := Permission(r.role, ActTenantProvision)
		if ok != r.allowed {
			t.Errorf("Permission(%q, tenant.provision) = %v, want %v (reason=%q)", r.role, ok, r.allowed, reason)
		}
		if !ok && reason == "" {
			t.Errorf("Permission(%q, tenant.provision) deny has empty reason", r.role)
		}
	}
}

func TestTKT384JourneyCompleteTuples(t *testing.T) {
	type row struct {
		role    Role
		allowed bool
	}
	rows := []row{
		{RoleOrgAdmin, true},
		{RoleB1PlatformAdmin, false},
		{RoleOrgMember, false},
		{RoleOrgViewer, false},
		{RoleProvider, false},
		{RoleConsumer, false},
		{RoleIndependent, false},
		{Role("bogus"), false},
		{Role(""), false},
	}
	for _, r := range rows {
		ok, reason := Permission(r.role, ActJourneyComplete)
		if ok != r.allowed {
			t.Errorf("Permission(%q, tenant.journey.complete) = %v, want %v (reason=%q)", r.role, ok, r.allowed, reason)
		}
		if !ok && reason == "" {
			t.Errorf("Permission(%q, tenant.journey.complete) deny has empty reason", r.role)
		}
	}
}
